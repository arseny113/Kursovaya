package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestBoundaries(t *testing.T) {
	for _, x := range []Input{low, high} {
		if x.validate() != nil {
			t.Fatal(x)
		}
	}
	for j := range low {
		x := low
		x[j] -= .001
		if x.validate() == nil {
			t.Fatal(j)
		}
	}
	for _, y := range []Quality{{12, 550, 210}, {13, 550, 210}} {
		if len(y.reasons(0)) != 0 || len(y.reasons(1)) != 3 {
			t.Fatal(y)
		}
	}
	if len((Quality{11.99, 549.9, 209.9}).reasons(0)) != 3 {
		t.Fatal("границы")
	}
}
func TestRegression(t *testing.T) {
	rows := dataset()
	for _, v := range rows {
		if v.X.validate() != nil || !v.Y.valid() {
			t.Fatal(v)
		}
	}
	m, r := train(rows, nil)
	if m.Degree != 2 || len(m.Coef) != 28 {
		t.Fatal(r)
	}
	for i, v := range r.Test.MAE {
		if v >= r.Base.MAE[i] {
			t.Fatal(i, v)
		}
	}
	for _, a := range r.Matrices {
		if a.TP+a.FP+a.FN+a.TN != 300 {
			t.Fatal(a)
		}
	}
	if r.Matrices[0] != (Matrix{59, 3, 13, 225}) {
		t.Fatal(r.Matrices)
	}
	// Подмена тестовых ответов не должна менять модель.
	for i := 1500; i < 1800; i++ {
		rows[i].Y = Quality{}
	}
	other, _ := train(rows, nil)
	if literal(m) != literal(other) {
		t.Fatal("тест повлиял на обучение")
	}
	for _, x := range []Input{{.65, 1150, 12.6, 40, 160, 45}, {.75, 1010, 11.95, 59, 140, 31}} {
		t.Log(x, m.predict(x).display())
	}
}
func TestAPI(t *testing.T) {
	a := &App{}
	h := a.routes()
	for _, v := range []struct {
		body string
		code int
	}{
		{`{"Action":"manual","X":[0.65]}`, 422}, {`{"Action":"manual","X":[0.6,1200,12,-1,150,35]}`, 422},
		{`{"extra":5}`, 400}, {`{}{}`, 400}, {`{"Action":"settings","Seconds":0}`, 422},
		{`{"Action":"settings","Margin":1,"Seconds":3}`, 200}, {`{"Action":"start"}`, 200},
		{`{"Action":"train"}`, 422}, {`{"Action":"stop"}`, 200}} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/action", strings.NewReader(v.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-GKL", "1")
		h.ServeHTTP(w, req)
		if w.Code != v.code {
			t.Fatal(v, w.Code)
		}
	}
}
func TestPostgres(t *testing.T) {
	if os.Getenv("GKL_INTEGRATION") != "1" || !strings.HasSuffix(os.Getenv("PGDATABASE"), "_test") {
		t.Skip("нужна отдельная пустая база с суффиксом _test")
	}
	db := DB{"psql"}
	b, err := db.sql("SELECT to_regnamespace('gkl') IS NULL;")
	if err != nil || string(b) != "t" {
		t.Fatal("ожидается пустая база", err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a := &App{db: db, state: Snapshot{Seconds: 1}}
	s := &a.state
	must(db.init())
	must(db.load(s))
	if s.Total != 48 || s.Trials != 40 || s.Alerts != 8 || s.Records[0].Y != (Quality{12.68, 633.1, 250.8}) {
		t.Fatal("начальное состояние")
	}
	if _, err := db.sql(demoSQL()); err == nil {
		t.Fatal("повторный импорт")
	}
	if _, err := db.sql("INSERT INTO lab(sheet,h,l,t) VALUES(999999,12,555,222);"); err == nil {
		t.Fatal("внешний ключ")
	}
	must(a.apply(Command{Action: "manual", X: []float64{.65, 1150, 12.6, 40, 160, 45}}))
	if s.Total != 49 {
		t.Fatal("новый лист")
	}
	cmd := Command{Action: "lab", ID: 49, Lab: []float64{12.51, 604, 238}}
	must(a.apply(cmd))
	if a.apply(cmd) == nil {
		t.Fatal("повторная проба")
	}
	err = a.apply(Command{Action: "train"})
	if err != nil && !strings.Contains(err.Error(), "отклонён") {
		t.Fatal(err)
	}
	t.Logf("Версия %d, дополнительных проб %d, результат %v", s.Version, s.Report.Extra, err)
	if s.Records[0].Version != 1 {
		t.Fatal("переписана история")
	}
	must(a.apply(Command{Action: "step"}))
	h := a.routes()
	check := func() int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/state", nil))
		var v struct{ Total int }
		must(json.Unmarshal(w.Body.Bytes(), &v))
		return v.Total
	}
	if check() != 50 || check() != 50 {
		t.Fatal("снимки")
	}
	must(a.apply(Command{Action: "start"}))
	end := time.Now().Add(12 * time.Second)
	for check() == 50 && time.Now().Before(end) {
		time.Sleep(100 * time.Millisecond)
	}
	a.mu.Lock()
	must(a.apply(Command{Action: "stop"}))
	a.mu.Unlock()
	if check() <= 50 {
		t.Fatal("автоподача")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/journal.csv", nil))
	if w.Code != 200 || strings.Count(w.Body.String(), "\n") != check() {
		t.Fatal("экспорт", w.Code)
	}
	var restored Snapshot
	must(db.load(&restored))
	if restored.Total != check() {
		t.Fatal("восстановление")
	}
	fmt.Println("Листов после проверки", restored.Total)
}
