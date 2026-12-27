package main

import (
	"fmt"
	"math"
	"testing"
	"time"
)

func TestSynthetic(t *testing.T) {
	a := &analyzer{}
	var tp, tn, fp, fn, correct, normal int
	for i := 0; i < 1050; i++ {
		actual := 500 + 16*math.Sin(float64(i)*0.4)
		burst := i >= 50 && i%25 == 0
		if burst {
			actual += 300
		}
		r := a.add(Metric{Timestamp: time.Now(), CPU: 50, RPS: actual})
		if i < 50 {
			continue
		}
		switch {
		case burst && r.Anomaly:
			tp++
		case burst:
			fn++
		case r.Anomaly:
			fp++
		default:
			tn++
		}
		if !burst {
			normal++
			if math.Abs(r.Prediction-actual)/actual <= 0.2 {
				correct++
			}
		}
	}
	acc := float64(tp+tn) / float64(tp+tn+fp+fn)
	fpr := float64(fp) / float64(fp+tn)
	pred := float64(correct) / float64(normal)
	fmt.Printf("TP=%d TN=%d FP=%d FN=%d accuracy=%.2f%% FPR=%.2f%% prediction=%.2f%%\n", tp, tn, fp, fn, acc*100, fpr*100, pred*100)
	if acc <= 0.7 || fpr >= 0.1 || pred <= 0.7 {
		t.Fatal("quality targets not met")
	}
}

func TestWindow(t *testing.T) {
	a := &analyzer{}
	for i := 0; i < 60; i++ {
		a.add(Metric{RPS: float64(i)})
	}
	r := a.latest()
	if r.Samples != 50 || r.AverageRPS != 34.5 {
		t.Fatalf("wrong rolling window: %+v", r)
	}
}
