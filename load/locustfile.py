import random
from locust import HttpUser, task, constant_throughput

class IoTUser(HttpUser):
    wait_time = constant_throughput(10)

    @task
    def send_metric(self):
        rps = 500 + random.uniform(-20, 20)
        if random.random() < 0.04:
            rps += 300
        self.client.post("/metrics", json={"cpu":random.uniform(40,60),"rps":rps})
