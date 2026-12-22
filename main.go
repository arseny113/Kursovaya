package main

import (
	"embed"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
)

//go:embed web/*
var web embed.FS

type App struct {
	mu    sync.Mutex
	db    DB
	state Snapshot
	stop  chan struct{}
}
type Command struct {
	Action              string
	X                   []float64
	Lab                 []float64
	ID, Margin, Seconds int
}

func (a *App) update(sql string) error {
	if _, err := a.db.sql(sql); err != nil {
		return err
	}
	return a.db.load(&a.state)
}
func (a *App) step() error {
	s := a.state
	x := sample(901001 + int64(s.Total)).X
	return a.update(addSheet(x, s.Model, s.Version, s.Margin, true, 0))
}
func (a *App) cycle(stop chan struct{}, sec int) {
	tick := time.NewTicker(time.Duration(sec) * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			a.mu.Lock()
			if !a.state.Running || a.stop != stop {
				a.mu.Unlock()
				return
			}
			if err := a.step(); err != nil {
				log.Print(err)
				a.state.Running = false
				a.state.Notice = "Поток остановлен. Проверьте PostgreSQL."
				a.mu.Unlock()
				return
			}
			a.mu.Unlock()
		}
	}
}
func (a *App) apply(c Command) error {
	s := &a.state
	if s.Running && c.Action != "stop" {
		return errors.New("остановите автоматическую подачу")
	}
	s.Notice = ""
	switch c.Action {
	case "step":
		return a.step()
	case "manual":
		if len(c.X) != 6 {
			return errors.New("нужны шесть показателей")
		}
		x := Input(c.X)
		if err := x.validate(); err != nil {
			return err
		}
		return a.update(addSheet(x, s.Model, s.Version, s.Margin, false, 0))
	case "settings":
		if c.Margin < 0 || c.Margin > 2 || c.Seconds < 1 || c.Seconds > 60 {
			return errors.New("проверьте запас и интервал")
		}
		s.Margin = c.Margin
		s.Seconds = c.Seconds
	case "start":
		s.Running = true
		a.stop = make(chan struct{})
		go a.cycle(a.stop, s.Seconds)
	case "stop":
		if s.Running {
			close(a.stop)
			s.Running = false
		}
	case "lab":
		if c.ID < 1 || len(c.Lab) != 3 || !Quality(c.Lab).valid() {
			return errors.New("проверьте номер и результаты пробы")
		}
		y := Quality(c.Lab).display()
		if !y.valid() {
			return errors.New("нагрузка после округления должна быть положительной")
		}
		var ok bool
		if err := a.db.read(fmt.Sprintf(`WITH added AS (
   INSERT INTO lab(sheet,h,l,t) SELECT id,%g,%g,%g FROM sheets WHERE id=%d
   ON CONFLICT DO NOTHING RETURNING sheet)
   SELECT to_json(EXISTS(SELECT 1 FROM added));`, y[0], y[1], y[2], c.ID), &ok); err != nil {
			return err
		}
		if !ok {
			return errors.New("лист не найден или проба уже введена")
		}
		return a.db.load(s)
	case "train":
		if err := a.db.retrain(*s); err != nil {
			return err
		}
		return a.db.load(s)
	case "refresh":
		return a.db.load(s)
	default:
		return errors.New("неизвестная команда")
	}
	return nil
}
func (a *App) api(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.Method == "POST" {
		if r.Header.Get("Content-Type") != "application/json" || r.Header.Get("X-GKL") != "1" {
			http.Error(w, "требуется JSON и X-GKL: 1", 415)
			return
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		var c Command
		if dec.Decode(&c) != nil || dec.Decode(&struct{}{}) != io.EOF {
			http.Error(w, "ошибка JSON", 400)
			return
		}
		if err := a.apply(c); err != nil {
			log.Print(err)
			msg := err.Error()
			if len(msg) >= 5 && msg[:5] == "psql:" {
				http.Error(w, "Проверьте подключение к PostgreSQL", 503)
				return
			}
			http.Error(w, msg, 422)
			return
		}
	}
	json.NewEncoder(w).Encode(a.state)
}
func (a *App) export(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	b, err := a.db.sql(`COPY (SELECT id,stamp,source,x[1] AS ratio,x[2] AS density,x[3] AS gap,
 x[4] AS speed,x[5] AS temp,x[6] AS minutes,version,margin,y[1] AS h,y[2] AS l,y[3] AS t,alarm,
 lab[1] AS actual_h,lab[2] AS actual_l,lab[3] AS actual_t FROM journal ORDER BY id)
 TO STDOUT WITH (FORMAT CSV,HEADER,DELIMITER ';');`)
	if err != nil {
		http.Error(w, "Не удалось выгрузить журнал", 503)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=journal.csv")
	w.Write(b)
}
func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/state", a.api)
	mux.HandleFunc("POST /api/action", a.api)
	mux.HandleFunc("GET /api/journal.csv", a.export)
	files, _ := fs.Sub(web, "web")
	mux.Handle("GET /", http.FileServer(http.FS(files)))
	return mux
}
func evaluate() error {
	rows := dataset()
	m, r := train(rows, nil)
	out, _ := json.MarshalIndent(r, "", "  ")
	fmt.Println(string(out))
	if err := os.MkdirAll("data", 0755); err != nil {
		return err
	}
	if err := os.WriteFile("data/metrics.json", out, 0644); err != nil {
		return err
	}
	f, err := os.Create("data/test.csv")
	if err != nil {
		return err
	}
	defer f.Close()
	c := csv.NewWriter(f)
	c.Comma = ';'
	c.Write([]string{"id", "ratio", "density", "gap", "speed", "temp", "minutes", "actual_h", "actual_l", "actual_t", "pred_h", "pred_l", "pred_t"})
	for i, row := range rows[1500:] {
		y := m.predict(row.X)
		line := []string{strconv.Itoa(1501 + i)}
		for _, arr := range [][]float64{row.X[:], row.Y[:], y[:]} {
			for _, v := range arr {
				line = append(line, strconv.FormatFloat(v, 'g', -1, 64))
			}
		}
		c.Write(line)
	}
	c.Flush()
	return c.Error()
}
func main() {
	seed := flag.Bool("seed", false, "создать data/demo.sql")
	eval := flag.Bool("evaluate", false, "сохранить метрики и прогнозы")
	port := flag.Int("port", 8787, "порт HTTP")
	flag.Parse()
	if *seed {
		if err := os.MkdirAll("data", 0755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile("data/demo.sql", []byte(demoSQL()), 0644); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *eval {
		if err := evaluate(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if os.Getenv("PGDATABASE") == "" {
		log.Fatal("Задайте PGDATABASE или используйте start.cmd")
	}
	a := &App{db: DB{"psql"}, state: Snapshot{Seconds: 5}}
	if err := a.db.init(); err != nil {
		log.Fatal(err)
	}
	if err := a.db.load(&a.state); err != nil {
		log.Fatal(err)
	}
	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	log.Printf("Гипсокартон • http://%s", addr)
	srv := http.Server{Addr: addr, Handler: a.routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
