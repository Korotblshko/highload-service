# Проверка API последовательными запросами. Запускать против одного pod.
import json, math, sys, urllib.request
url = sys.argv[1] if len(sys.argv)>1 else "http://localhost:8080"
tp=tn=fp=fn=good=normal=0
for i in range(1050):
    burst = i>=50 and i%25==0
    value = 500 + 16*math.sin(i*0.4) + (300 if burst else 0)
    data = json.dumps({"cpu":50,"rps":value}).encode()
    req = urllib.request.Request(url+"/metrics",data=data,headers={"Content-Type":"application/json"})
    with urllib.request.urlopen(req,timeout=5) as response:
        r=json.load(response)
    if i<50: continue
    flag=r["anomaly"]
    if burst and flag: tp+=1
    elif burst: fn+=1
    elif flag: fp+=1
    else: tn+=1
    if not burst:
        normal+=1
        good += abs(r["prediction"]-value)/value<=0.2
print(f"TP={tp} TN={tn} FP={fp} FN={fn}")
print(f"Accuracy={(tp+tn)/(tp+tn+fp+fn):.2%}, FPR={fp/(fp+tn):.2%}, Prediction accuracy={good/normal:.2%}")
