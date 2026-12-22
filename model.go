package main

import (
	"errors"
	"math"
	"math/rand"
	"sort"
)

type Input [6]float64   // вода/гипс, плотность смеси, зазор, скорость, температура, время
type Quality [3]float64 // толщина, продольная и поперечная нагрузки
type Sample struct {
	X Input
	Y Quality
}
type Model struct {
	Degree int
	Coef   []Quality
}
type Score struct{ MAE, RMSE, P95 Quality }
type Matrix struct{ TP, FP, FN, TN int }
type Report struct {
	Base, Linear, Quad, Test Score
	Median                   Quality
	Matrices                 [3]Matrix
	Degree, Extra            int
}

var low = Input{.54, 1000, 11.9, 20, 135, 30}
var high = Input{.76, 1300, 13.3, 60, 185, 60}
var fields = [6]string{"Вода / гипс", "Плотность", "Зазор", "Скорость", "Температура", "Время сушки"}

func (x Input) validate() error {
	for j, v := range x {
		if math.IsNaN(v) || v < low[j] || v > high[j] {
			return errors.New(fields[j] + ": вне диапазона")
		}
	}
	return nil
}
func (y Quality) valid() bool {
	return y[0] >= 8 && y[0] <= 18 && y[1] > 0 && y[1] <= 2000 && y[2] > 0 && y[2] <= 1000
}
func round(v float64, n int) float64 { k := math.Pow10(n); return math.Round(v*k) / k }
func (y Quality) display() Quality   { return Quality{round(y[0], 2), round(y[1], 1), round(y[2], 1)} }
func (y Quality) reasons(k float64) []string {
	a := []string{}
	if y[0] < 12+.05*k || y[0] > 13-.05*k {
		a = append(a, "Толщина")
	}
	if y[1] < 550+10*k {
		a = append(a, "Продольная нагрузка")
	}
	if y[2] < 210+5*k {
		a = append(a, "Поперечная нагрузка")
	}
	return a
}

// Масштабы заданы областью стенда и не зависят от тестовых наблюдений.
func (x Input) features(degree int) []float64 {
	a := []float64{1}
	for j, v := range x {
		a = append(a, 2*(v-low[j])/(high[j]-low[j])-1)
	}
	if degree == 2 {
		for i := 1; i <= 6; i++ {
			for j := i; j <= 6; j++ {
				a = append(a, a[i]*a[j])
			}
		}
	}
	return a
}

// Независимые от регрессора уравнения учебного генератора.
// Шум имитирует разброс сводных измерений. Это не калибровка линии.
func sample(seed int64) Sample {
	rng := rand.New(rand.NewSource(seed))
	var x Input
	for j := range x {
		x[j] = round(low[j]+(high[j]-low[j])*rng.Float64(), [6]int{3, 0, 2, 1, 1, 1}[j])
	}
	a := x.features(1)
	w, d, g, v, t, m := a[1], a[2], a[3], a[4], a[5], a[6]
	dry := t + .85*m - .5*w
	penalty := math.Pow(math.Max(0, math.Abs(dry)-.45), 1.6)
	h := 12.5 + .57*g + .07*d - .055*v - .055*w - .025*dry + .036*rng.NormFloat64()
	l := 605 + 40*d - 36*w + 52*(h-12.5) - 28*penalty - 7*v + 9*rng.NormFloat64()
	c := 237 + 17*d - 16*w + 23*(h-12.5) - 12*penalty - 6*v + 4*rng.NormFloat64()
	return Sample{x, Quality{h, l, c}.display()}
}
func dataset() []Sample {
	rows := make([]Sample, 1800)
	for i := range rows {
		rows[i] = sample(707000 + int64(i))
	}
	return rows
}

// Общая матрица нормальных уравнений и три правые части.
// Диагональная добавка 0,1 не применяется к свободному члену.
func fit(rows []Sample, degree int) Model {
	n := len(Input{}.features(degree))
	a := make([][]float64, n)
	for i := range a {
		a[i] = make([]float64, n+3)
		if i > 0 {
			a[i][i] = .1
		}
	}
	for _, r := range rows {
		f := r.X.features(degree)
		for i, u := range f {
			for j, v := range f {
				a[i][j] += u * v
			}
			for j, y := range r.Y {
				a[i][n+j] += u * y
			}
		}
	}
	for i := range a {
		p := i
		for j := i + 1; j < n; j++ {
			if math.Abs(a[j][i]) > math.Abs(a[p][i]) {
				p = j
			}
		}
		a[p], a[i] = a[i], a[p]
		pivot := a[i][i]
		for j := i; j < n+3; j++ {
			a[i][j] /= pivot
		}
		for j := range a {
			if i != j {
				v := a[j][i]
				for k := i; k < n+3; k++ {
					a[j][k] -= a[i][k] * v
				}
			}
		}
	}
	m := Model{degree, make([]Quality, n)}
	for i := range a {
		copy(m.Coef[i][:], a[i][n:])
	}
	return m
}
func (m Model) predict(x Input) Quality {
	var out Quality
	for i, v := range x.features(m.Degree) {
		for j, b := range m.Coef[i] {
			out[j] += b * v
		}
	}
	return out
}
func assess(rows []Sample, predict func(Input) Quality) Score {
	var s Score
	var abs [3][]float64
	n := float64(len(rows))
	for _, r := range rows {
		pred := predict(r.X)
		for j, y := range r.Y {
			e := math.Abs(y - pred[j])
			s.MAE[j] += e / n
			s.RMSE[j] += e * e / n
			abs[j] = append(abs[j], e)
		}
	}
	for j := range abs {
		sort.Float64s(abs[j])
		s.RMSE[j] = math.Sqrt(s.RMSE[j])
		s.P95[j] = abs[j][int(math.Ceil(n*.95))-1]
	}
	return s
}
func loss(s, base Score) float64 {
	var sum float64
	for j, e := range s.MAE {
		sum += e / base.MAE[j]
	}
	return sum / 3
}
func train(rows, extra []Sample) (Model, Report) {
	train := append(rows[:1200:1200], extra...)
	valid, test := rows[1200:1500], rows[1500:]
	r := Report{Extra: len(extra)}
	for j := range r.Median {
		col := make([]float64, len(train))
		for i, v := range train {
			col[i] = v.Y[j]
		}
		sort.Float64s(col)
		r.Median[j] = (col[(len(col)-1)/2] + col[len(col)/2]) / 2
	}
	median := func(Input) Quality { return r.Median }
	norm := assess(valid, median)
	lin, quad := fit(train, 1), fit(train, 2)
	r.Linear = assess(valid, lin.predict)
	r.Quad = assess(valid, quad.predict)
	m := lin
	if loss(r.Quad, norm) < loss(r.Linear, norm) {
		m = quad
	}
	r.Degree = m.Degree
	r.Base = assess(test, median)
	r.Test = assess(test, m.predict)
	for _, row := range test {
		bad := len(row.Y.reasons(0)) > 0
		pred := m.predict(row.X).display()
		for i := range r.Matrices {
			alarm := len(pred.reasons(float64(i))) > 0
			a := &r.Matrices[i]
			switch {
			case bad && alarm:
				a.TP++
			case alarm:
				a.FP++
			case bad:
				a.FN++
			default:
				a.TN++
			}
		}
	}
	return m, r
}
