# Замер двух вариантов GET /analyze, на одном pod с предварительно заполненным кэшем.
import sys, time, urllib.request, statistics
base = sys.argv[1] if len(sys.argv)>1 else "http://localhost:8080"
def test(path):
    times, hits = [], 0
    for _ in range(300):
        start=time.perf_counter()
        with urllib.request.urlopen(base+path,timeout=5) as r:
            r.read()
            hits += r.headers.get("X-Cache")=="HIT"
        times.append((time.perf_counter()-start)*1000)
    return statistics.mean(times), hits
fresh,_=test("/analyze?fresh=1")
cached,hits=test("/analyze")
print(f"Fresh: {fresh:.3f} ms; cached: {cached:.3f} ms; hits: {hits}/300")
print(f"Change: {(fresh-cached)/fresh*100:.1f}%")
