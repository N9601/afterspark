# Afterspark in Kubernetes

Runs one shock as a Job in a test cluster. You need Docker, [kind](https://kind.sigs.k8s.io) and kubectl.

```bash
docker build -t afterspark:dev .
docker build -t afterspark-practice:dev --target practice .
kind create cluster
kind load docker-image afterspark:dev afterspark-practice:dev

kubectl apply -f examples/kubernetes/
kubectl wait --for=condition=failed --timeout=5m job/afterspark
kubectl logs job/afterspark
```

The Job is meant to fail here: the practice app gets stuck. Add `--fixed` to its `args` in [app.yaml](app.yaml), delete the Job, apply both files again, and wait for `condition=complete` instead.

For your own app, change two things. Point the app at `afterspark:7001` where it now uses its database's address, and set `--dependency` in [afterspark.yaml](afterspark.yaml) to that address. The app cannot reach its database while the Job is not running, so do this only in a test copy.
