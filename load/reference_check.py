# Независимая проверка формул на Python (не является запуском Go-сервиса).
from math import sin, sqrt
from statistics import mean
w=[]
tp=tn=fp=fn=normal=good=0
for i in range(1050):
    burst = i>=50 and i%25==0
    x=500+16*sin(i*0.4)+(300 if burst else 0)
    if len(w)==50:
        m=mean(w)
        sd=sqrt(mean((v-m)**2 for v in w))
        flag=abs(x-m)>2*sd
        if burst and flag: tp+=1
        elif burst: fn+=1
        elif flag: fp+=1
        else: tn+=1
        if not burst:
            normal+=1
            good+=abs(m-x)/x<=0.2
    w=(w+[x])[-50:]
print("Python reference calculation (not Go runtime)")
print(f"TP={tp} TN={tn} FP={fp} FN={fn}")
print(f"accuracy={(tp+tn)/(tp+tn+fp+fn):.2%}, FPR={fp/(fp+tn):.2%}, prediction={good/normal:.2%}")
