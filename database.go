package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

//go:embed schema.sql
var schema string

type Record struct {
	ID              int
	Stamp, Source   string
	X               Input
	Version, Margin int
	Y               Quality
	Alarm           bool
	Lab             *Quality
	Reasons         []string
}
type Snapshot struct {
	Records               []Record
	Version               int
	Report                Report
	Model                 Model `json:"-"`
	Total, Trials, Alerts int
	Running               bool
	Seconds, Margin       int
	Notice                string
}
type DB struct{ PSQL string }

// Каждый вызов использует одно соединение psql и один пакет SQL.
// Содержимое пакета идёт через stdin. Пароль не попадает в командную строку.
func (db DB) sql(query string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, db.PSQL, "-X", "-qAtw", "-v", "ON_ERROR_STOP=1")
	cmd.Env = append(os.Environ(), "PGCLIENTENCODING=UTF8", "PGCONNECT_TIMEOUT=4")
	cmd.Stdin = strings.NewReader("SET client_min_messages=warning; SET search_path TO gkl, pg_catalog;\n" + query + "\n")
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("psql: %w %s", err, stderr.String())
	}
	return bytes.TrimSpace(out.Bytes()), nil
}
func (db DB) read(q string, dst any) error {
	b, err := db.sql(q)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

// Единственный текстовый литерал с данными. На входе структуры с числами
// и фиксированными именами полей. Экранирование продублировано для кавычек.
func literal(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return "'" + strings.ReplaceAll(string(b), "'", "''") + "'::jsonb"
}
func addVersion(m Model, r Report) string {
	return fmt.Sprintf("INSERT INTO versions(model,report) VALUES (%s,%s);\n", literal(m), literal(r))
}
func addSheet(x Input, m Model, version, margin int, demo bool, minutesAgo int) string {
	source := "manual"
	if demo {
		source = "demo"
	}
	y := m.predict(x).display()
	return fmt.Sprintf(`WITH item AS (
 INSERT INTO sheets(created,source,ratio,density,gap,speed,temp,minutes)
 VALUES (now() - interval '%d minutes','%s',%g,%g,%g,%g,%g,%g) RETURNING id)
 INSERT INTO forecasts(sheet,version,margin,h,l,t,alarm)
 SELECT id,%d,%d,%g,%g,%g,%t FROM item;
`, minutesAgo, source, x[0], x[1], x[2], x[3], x[4], x[5], version, margin, y[0], y[1], y[2], len(y.reasons(float64(margin))) > 0)
}
func demoSQL() string {
	rows := dataset()
	m, r := train(rows, nil)
	var b strings.Builder
	b.WriteString("BEGIN;\n" + schema + "\n")
	b.WriteString("DO $$ BEGIN IF EXISTS(SELECT 1 FROM versions) OR EXISTS(SELECT 1 FROM samples) THEN RAISE EXCEPTION 'Nonempty gkl schema'; END IF; END $$;\n")
	b.WriteString("INSERT INTO samples(id,part,x,y) VALUES\n")
	for i, row := range rows {
		part := "train"
		if i >= 1200 {
			part = "valid"
		}
		if i >= 1500 {
			part = "test"
		}
		if i > 0 {
			b.WriteString(",\n")
		}
		x, y := row.X, row.Y
		fmt.Fprintf(&b, "(%d,'%s',ARRAY[%g,%g,%g,%g,%g,%g],ARRAY[%g,%g,%g])", i+1, part, x[0], x[1], x[2], x[3], x[4], x[5], y[0], y[1], y[2])
	}
	b.WriteString(";\n" + addVersion(m, r))
	for i := 1; i <= 48; i++ {
		a := sample(901000 + int64(i))
		b.WriteString(addSheet(a.X, m, 1, 0, true, (48-i)*5))
		if i <= 40 {
			fmt.Fprintf(&b, "INSERT INTO lab SELECT id,created+interval '25 minutes',%g,%g,%g FROM sheets WHERE id=%d;\n", a.Y[0], a.Y[1], a.Y[2], i)
		}
	}
	b.WriteString("COMMIT;\n")
	return b.String()
}
func (db DB) init() error {
	b, err := db.sql("SELECT to_regclass('gkl.versions') IS NOT NULL;")
	if err != nil {
		return err
	}
	if string(b) == "f" {
		_, err = db.sql(demoSQL())
		return err
	}
	if string(b) != "t" {
		return errors.New("не удалось проверить схему gkl")
	}
	return nil
}
func (db DB) load(s *Snapshot) error {
	var row struct {
		Version               int
		Model                 Model
		Report                Report
		Records               []Record
		Total, Trials, Alerts int
	}
	err := db.read(`SELECT json_build_object('Version',v.id,'Model',model,'Report',report,
 'Total',(SELECT count(*) FROM sheets),'Trials',(SELECT count(*) FROM lab),
 'Alerts',(SELECT count(*) FROM forecasts WHERE alarm),
 'Records',(SELECT json_agg(q ORDER BY id DESC) FROM (SELECT * FROM journal ORDER BY id DESC LIMIT 100) q))
 FROM versions v ORDER BY id DESC LIMIT 1;`, &row)
	if err != nil {
		return err
	}
	if len(row.Model.Coef) != len(Input{}.features(row.Model.Degree)) {
		return errors.New("повреждены коэффициенты")
	}
	s.Version, s.Model, s.Report = row.Version, row.Model, row.Report
	s.Records, s.Total, s.Trials, s.Alerts = row.Records, row.Total, row.Trials, row.Alerts
	for i := range s.Records {
		v := &s.Records[i]
		v.Reasons = v.Y.reasons(float64(v.Margin))
	}
	return nil
}
func (db DB) retrain(s Snapshot) error {
	var a struct {
		Base, Extra []Sample
		IDs         []int
	}
	err := db.read(`SELECT json_build_object(
 'Base',(SELECT json_agg(json_build_object('X',x,'Y',y) ORDER BY id) FROM samples),
 'Extra',(SELECT json_agg(json_build_object('X',x,'Y',lab) ORDER BY id) FROM journal WHERE lab IS NOT NULL),
 'IDs',(SELECT json_agg(sheet ORDER BY sheet) FROM lab));`, &a)
	if err != nil {
		return err
	}
	if len(a.Base) != 1800 {
		return errors.New("ожидалось 1800 исходных строк")
	}
	if len(a.Extra) <= s.Report.Extra {
		return errors.New("сначала зарегистрируйте новую пробу")
	}
	m, r := train(a.Base, a.Extra)
	// Одинаковые масштабы для обеих версий. Тест при выборе не используется.
	prev := s.Report.Linear
	if s.Model.Degree == 2 {
		prev = s.Report.Quad
	}
	next := r.Linear
	if m.Degree == 2 {
		next = r.Quad
	}
	scale := Score{MAE: Quality{.05, 10, 5}}
	if loss(next, scale) > loss(prev, scale) {
		return errors.New("кандидат отклонён по проверочной ошибке")
	}
	_, err = db.sql("BEGIN;\n" + addVersion(m, r) +
		"INSERT INTO training_lab SELECT currval(pg_get_serial_sequence('gkl.versions','id')),value::int FROM jsonb_array_elements_text(" + literal(a.IDs) + "); COMMIT;")
	return err
}
