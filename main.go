package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	_ "net/http/pprof"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
)

const windowSize = 50
const cacheKey = "metrics:latest"

type Metric struct {
	Timestamp time.Time `json:"timestamp"`
	CPU       float64   `json:"cpu"`
	RPS       float64   `json:"rps"`
}

type Result struct {
	Metric
	AverageCPU float64 `json:"average_cpu"`
	AverageRPS float64 `json:"average_rps"`
	Prediction float64 `json:"prediction"`
	ZScore     float64 `json:"z_score"`
	Anomaly    bool    `json:"anomaly"`
	Samples    int     `json:"samples"`
	Pod        string  `json:"pod"`
}

type job struct {
	metric Metric
	reply  chan Result
}

type analyzer struct {
	mu     sync.RWMutex
	window []Metric
	last   Result
	pod    string
}

var (
	requests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "iot_requests_total", Help: "HTTP requests.",
	}, []string{"path", "status"})
	latency = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name: "iot_request_duration_seconds", Help: "HTTP request duration.",
		Buckets: []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1},
	}, []string{"path"})
	anomalies = promauto.NewCounter(prometheus.CounterOpts{
		Name: "iot_anomalies_total", Help: "Detected anomalies.",
	})
	events = promauto.NewCounter(prometheus.CounterOpts{
		Name: "iot_events_total", Help: "Processed events.",
	})
	cacheHits = promauto.NewCounter(prometheus.CounterOpts{
		Name: "iot_cache_hits_total", Help: "Redis cache hits.",
	})
	average = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "iot_average_rps", Help: "Rolling average of incoming RPS values.",
	})
)

func stats(w []Metric) (cpu, rps, sigma float64) {
	if len(w) == 0 {
		return
	}
	for _, m := range w {
		cpu += m.CPU
		rps += m.RPS
	}
	cpu /= float64(len(w))
	rps /= float64(len(w))
	for _, m := range w {
		sigma += (m.RPS - rps) * (m.RPS - rps)
	}
	sigma = math.Sqrt(sigma / float64(len(w)))
	return
}

func (a *analyzer) add(m Metric) Result {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, mean, sigma := stats(a.window)
	r := Result{Metric: m, Prediction: mean, Pod: a.pod}
	// Сравниваем с предыдущими 50 событиями, до добавления нового.
	if len(a.window) == windowSize {
		if sigma > 0 {
			r.ZScore = (m.RPS - mean) / sigma
			r.Anomaly = math.Abs(r.ZScore) > 2
		} else {
			r.Anomaly = m.RPS != mean
		}
	}
	if len(a.window) == windowSize {
		copy(a.window, a.window[1:])
		a.window[windowSize-1] = m
	} else {
		a.window = append(a.window, m)
	}
	r.AverageCPU, r.AverageRPS, _ = stats(a.window)
	r.Samples = len(a.window)
	a.last = r
	return r
}

func (a *analyzer) latest() Result {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.last
}

func (a *analyzer) fresh() Result {
	a.mu.RLock()
	defer a.mu.RUnlock()
	r := a.last
	r.AverageCPU, r.AverageRPS, _ = stats(a.window)
	return r
}

func worker(a *analyzer, queue <-chan job) {
	for j := range queue {
		r := a.add(j.metric)
		events.Inc()
		average.Set(r.AverageRPS)
		if r.Anomaly {
			anomalies.Inc()
		}
		j.reply <- r
	}
}

// Пишем последний результат в Redis раз в 100 мс, не блокируя прием событий.
func cacheWorker(a *analyzer, client *redis.Client) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for range ticker.C {
		r := a.latest()
		if r.Samples == 0 {
			continue
		}
		data, err := json.Marshal(r)
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		_ = client.Set(ctx, cacheKey+":"+a.pod, data, 30*time.Second).Err()
		cancel()
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Print(err)
	}
}

func submit(queue chan<- job, w http.ResponseWriter, r *http.Request) int {
	var m Metric
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := json.NewDecoder(r.Body).Decode(&m); err != nil ||
		m.CPU < 0 || m.CPU > 100 || m.RPS < 0 || m.RPS > 1e9 {
		writeJSON(w, 400, map[string]string{"error": "invalid metric"})
		return 400
	}
	if m.Timestamp.IsZero() {
		m.Timestamp = time.Now().UTC()
	}
	j := job{metric: m, reply: make(chan Result, 1)}
	select {
	case queue <- j:
	case <-r.Context().Done():
		return 408
	default:
		writeJSON(w, 503, map[string]string{"error": "queue full"})
		return 503
	}
	select {
	case result := <-j.reply:
		writeJSON(w, 200, result)
		return 200
	case <-r.Context().Done():
		return 408
	}
}

func analyze(a *analyzer, client *redis.Client, w http.ResponseWriter, r *http.Request) int {
	if r.URL.Query().Get("fresh") != "1" && client != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 100*time.Millisecond)
		data, err := client.Get(ctx, cacheKey+":"+a.pod).Bytes()
		cancel()
		if err == nil {
			var result Result
			if json.Unmarshal(data, &result) == nil {
				cacheHits.Inc()
				w.Header().Set("X-Cache", "HIT")
				writeJSON(w, 200, result)
				return 200
			}
		}
	}
	w.Header().Set("X-Cache", "MISS")
	writeJSON(w, 200, a.fresh())
	return 200
}

func measure(path string, handler func(http.ResponseWriter, *http.Request) int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		status := handler(w, r)
		requests.WithLabelValues(path, strconv.Itoa(status)).Inc()
		latency.WithLabelValues(path).Observe(time.Since(start).Seconds())
	}
}

func main() {
	pod, _ := os.Hostname()
	a := &analyzer{pod: pod}
	queue := make(chan job, 1024)
	go worker(a, queue)

	var client *redis.Client
	if addr := os.Getenv("REDIS_ADDR"); addr != "" {
		client = redis.NewClient(&redis.Options{
			Addr: addr, PoolSize: 20, MaxRetries: -1,
			DialTimeout: 100 * time.Millisecond, ReadTimeout: 100 * time.Millisecond,
			WriteTimeout: 100 * time.Millisecond,
		})
		go cacheWorker(a, client)
		defer client.Close()
	}

	scrape := promhttp.Handler()
	post := measure("/metrics", func(w http.ResponseWriter, r *http.Request) int {
		return submit(queue, w, r)
	})
	http.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			post(w, r)
		case http.MethodGet:
			scrape.ServeHTTP(w, r)
		default:
			w.WriteHeader(405)
		}
	})
	http.HandleFunc("/analyze", measure("/analyze", func(w http.ResponseWriter, r *http.Request) int {
		if r.Method != http.MethodGet {
			w.WriteHeader(405)
			return 405
		}
		return analyze(a, client, w, r)
	}))
	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})
	server := &http.Server{Addr: ":8080", ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	log.Println("service started on :8080")
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
