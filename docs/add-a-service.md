# Tutorial: add your own service

You will write a tiny service that uses RabbitMQ, and add it to an environment that is already running. It takes about 10 minutes.

The service is called `hello`. A `POST` puts a message in a RabbitMQ queue; a `GET` takes one out.

**Before you start:** the local stack must be running (`deploy/local/up.sh`), and you need an environment, such as one created through the [API](../README.md#api). Run every step in the same terminal.

## 1. Choose the environment

Replace `testraul` with the name of your environment:

```bash
ENV_NAME=testraul
GIT=http://dev:local-dev-only@localhost:3000/dev
WORK=~/hello-tutorial
mkdir -p $WORK/hello/.devops $WORK/hello/.gitea/workflows
cd $WORK/hello
```

## 2. Write the service

The code. `RABBITMQ_URL` is set by the platform:

```bash
cat > app.py <<'EOF'
import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import pika

QUEUE = "hello"


def with_queue(action):
    params = pika.URLParameters(os.environ["RABBITMQ_URL"])
    params.socket_timeout = 5
    connection = pika.BlockingConnection(params)
    try:
        channel = connection.channel()
        channel.queue_declare(QUEUE, durable=True)
        return action(channel)
    finally:
        connection.close()


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/health":
            return self.reply(200, {"status": "ok"})
        self.run(lambda ch: ch.basic_get(QUEUE, auto_ack=True)[2], "received")

    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        self.run(lambda ch: ch.basic_publish("", QUEUE, body) or body, "sent")

    def run(self, action, label):
        if self.path != "/hello":
            return self.reply(404, {"error": "not found"})
        try:
            message = with_queue(action)
            self.reply(200, {label: message.decode() if message else None})
        except Exception as error:
            self.reply(503, {"error": repr(error)})

    def reply(self, status, body):
        data = json.dumps(body).encode() + b"\n"
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


ThreadingHTTPServer(("", 8080), Handler).serve_forever()
EOF
```

How to build its image:

```bash
cat > Dockerfile <<'EOF'
FROM python:3.13-alpine
RUN pip install --no-cache-dir pika==1.3.2
COPY app.py /app.py
ENV PYTHONUNBUFFERED=1
USER 65534
CMD ["python", "/app.py"]
EOF
```

How the platform should run it. `rabbitmq: true` is all it takes to get a broker: the environment's own vhost on the shared RabbitMQ, in `RABBITMQ_URL`.

```bash
cat > .devops/testing-env.yaml <<'EOF'
version: 1
port: 8080
healthPath: /health
route: /hello
rabbitmq: true
EOF
```

(Every service also gets its own address, here `http://<env>-hello.testings.localhost:8088`, serving from `/`. Handy for a frontend or a Swagger page.)

CI, which builds an image for every push and tags it with the commit:

```bash
cat > .gitea/workflows/image.yaml <<'EOF'
on: push
defaults:
  run:
    shell: sh
jobs:
  image:
    runs-on: docker
    steps:
      - run: |
          set -e
          git clone -q "${{ github.server_url }}/${{ github.repository }}.git" src
          cd src
          git checkout -q "${{ github.sha }}"
          image="localhost:5001/${{ github.event.repository.name }}:${{ github.sha }}"
          docker build -t "$image" .
          docker push -q "$image"
EOF
```

## 3. Push it

Pushing creates the repository in Gitea:

```bash
git init -q -b main
git add -A
git commit -qm "Add hello service"
git remote add origin $GIT/hello.git
git push -q origin main
COMMIT=$(git rev-parse HEAD)
```

Wait for CI to build the image. You can watch it at http://localhost:3000/dev/hello/actions.

```bash
until curl -fsS localhost:5001/v2/hello/tags/list 2>/dev/null | grep -q $COMMIT; do echo "building..."; sleep 5; done; echo "image ready"
```

If it is still building after 5 minutes, look for an error on that page.

## 4. Add it to the catalog

This makes the platform aware of the service:

```bash
git clone -q $GIT/argo-cd-devops.git $WORK/gitops
cd $WORK/gitops
cat > catalog/hello.yaml <<'EOF'
name: hello
repo: http://localhost:3000/dev/hello.git
image: localhost:5001/hello
EOF
git add -A
git commit -qm "Add hello to the catalog"
git pull -q --rebase
git push -q
```

From now on, new environments can also include `{"name":"hello","branch":"main"}` when you create them through the API.

## 5. Add it to your running environment

Here you edit the environment's file in Git by hand, to see what the platform does. (Through the API, `PUT /api/environments/{name}` with the full list of services does the same.) `services` is the last key in the file, so you can append to it:

```bash
cat >> envs/$ENV_NAME.yaml <<EOF
    - name: hello
      branch: main
      commit: "$COMMIT"
      image: localhost:5001/hello
      port: 8080
      healthPath: /health
      route: /hello
      rabbitmq: true
EOF
git add -A
git commit -qm "Add hello to $ENV_NAME"
git pull -q --rebase
git push -q
```

Within about a minute, `hello` appears in the [Argo CD UI](http://argocd.localhost:8088), after a short Job that makes sure the environment has its vhost. Wait for it to answer:

```bash
URL=http://$ENV_NAME.testings.localhost:8088/hello
until curl -fs $URL; do echo "deploying..."; sleep 5; done
```

It is ready when you see `{"received": null}`: the service reached RabbitMQ, and the queue is empty.

## 6. Try it

```bash
curl -d "first message" $URL
curl -d "second message" $URL
docker exec testing-envs-rabbitmq-1 rabbitmqctl list_queues -p $ENV_NAME
curl $URL
curl $URL
curl $URL
```

The broker lists the `hello` queue with 2 messages. The `GET`s then return the first, the second, and `null`.

## 7. Deploy a change

Environments stay on one commit, so pushing code changes nothing until you update the commit in the environment's file:

```bash
cd $WORK/hello
sed -i.bak 's/"received"/"got"/' app.py && rm app.py.bak
git commit -qam "Rename received to got"
git push -q origin main
OLD=$COMMIT
COMMIT=$(git rev-parse HEAD)
until curl -fsS localhost:5001/v2/hello/tags/list | grep -q $COMMIT; do echo "building..."; sleep 5; done
cd $WORK/gitops
git pull -q --rebase
sed -i.bak "s/$OLD/$COMMIT/" envs/$ENV_NAME.yaml && rm envs/$ENV_NAME.yaml.bak
git commit -qam "Update hello in $ENV_NAME"
git push -q
until curl -s $URL | grep '"got"'; do echo "deploying..."; sleep 5; done
```

It ends with `{"got": null}`.

## 8. Clean up

Remove the service from the environment and the catalog. This works because `hello` is the last service in the file:

```bash
cd $WORK/gitops
git pull -q --rebase
sed -i.bak '/- name: hello$/,$d' envs/$ENV_NAME.yaml && rm envs/$ENV_NAME.yaml.bak
git rm -q catalog/hello.yaml
git add -A
git commit -qm "Remove hello"
git push -q
```

Argo CD removes `hello`. The environment's vhost stays until the environment itself is deleted. To do the tutorial again, delete the repository in Gitea (http://localhost:3000/dev/hello/settings) and the `~/hello-tutorial` folder.

## If something goes wrong

| Problem | Look at |
|---|---|
| The image is never ready | The build log: http://localhost:3000/dev/hello/actions |
| `hello` does not appear in Argo CD | The environment's error there; usually wrong indentation in its file |
| `hello` appears but does not answer | `docker exec testing-envs-k3s-1 kubectl logs -n env-$ENV_NAME deploy/hello` |
| `503` with a connection error | RabbitMQ is still starting; wait a few seconds |
| Pods stuck in `Pending`, or everything is slow | Not enough memory; delete an environment you are not using |
