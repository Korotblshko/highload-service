# Highload service

Сервис получает метрики CPU и RPS, считает среднее по последним 50 событиям и ищет аномалии по z-score. Redis хранит последний результат, Prometheus собирает метрики.

## Запуск

Нужны Docker, Minikube, kubectl, Python и Go 1.22+.

```bash
go mod tidy
go test -v ./...
minikube start --cpus=2 --memory=4096
minikube addons enable ingress
minikube addons enable metrics-server
minikube image build -t go-service:local .
kubectl apply -f k8s/
kubectl get pods
kubectl get hpa
```

Дождаться запуска всех pod. В отдельных терминалах:

```bash
kubectl port-forward svc/go-service 8080:8080
kubectl port-forward svc/grafana 3000:3000
kubectl port-forward svc/prometheus 9090:9090
kubectl port-forward svc/alertmanager 9093:9093
```

Grafana: http://localhost:3000 (admin/admin, локальная среда). Prometheus: http://localhost:9090.
Для нагрузочного теста лучше направить трафик через Ingress, чтобы запросы распределялись по репликам:
```bash
kubectl port-forward -n ingress-nginx svc/ingress-nginx-controller 8081:80
```

## Тесты

При работающем port-forward сервиса:
```bash
curl -X POST http://localhost:8080/metrics -H "Content-Type: application/json" -d '{"cpu":55,"rps":500}'
curl http://localhost:8080/analyze
python load/check.py
python load/cache_test.py
pip install -r load/requirements.txt
locust -f load/locustfile.py --headless -H http://localhost:8081 -u 50 -r 10 -t 5m --csv=evidence/load500
locust -f load/locustfile.py --headless -H http://localhost:8081 -u 110 -r 20 -t 5m --csv=evidence/load1000
```
В ходе теста: `kubectl get hpa -w`, `kubectl top pods`.
Сохранять фактические CSV и скриншоты. 110 пользователей дают целевую интенсивность около 1100 RPS, факт смотреть в CSV.
Для pprof: `go tool pprof http://localhost:8080/debug/pprof/profile?seconds=15`.
