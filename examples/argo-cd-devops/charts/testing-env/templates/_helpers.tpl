{{- define "env.namespace" -}}
env-{{ required "name is required" .Values.name }}
{{- end }}

{{- define "env.labels" -}}
app: testing-envs
env: {{ .Values.name | quote }}
owner: {{ required "owner is required" .Values.owner | quote }}
{{- end }}

{{- /* "true" if any service wants RabbitMQ, otherwise empty */ -}}
{{- define "env.rabbitmq" -}}
{{- $want := false }}
{{- range .Values.services }}{{ if .rabbitmq }}{{ $want = true }}{{ end }}{{ end }}
{{- if $want }}true{{ end }}
{{- end }}

{{- /* Deployment + Service for a database or broker.
       Args: root, name, image, port, env (map), service (optional), seed (optional map), dataPath */ -}}
{{- define "env.backing" -}}
apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ .name }}
  namespace: {{ include "env.namespace" .root }}
  labels:
    {{- include "env.labels" .root | nindent 4 }}
    component: {{ .name }}
    {{- with .service }}
    service: {{ . }}
    {{- end }}
spec:
  replicas: 1
  strategy: { type: Recreate }
  selector:
    matchLabels: { component: {{ .name }} }
  template:
    metadata:
      labels:
        {{- include "env.labels" .root | nindent 8 }}
        component: {{ .name }}
      {{- with .seed }}
      annotations:
        checksum/seed: {{ toJson . | sha256sum }}
      {{- end }}
    spec:
      enableServiceLinks: false
      automountServiceAccountToken: false
      containers:
        - name: main
          image: {{ .image }}
          ports: [{ containerPort: {{ .port }} }]
          {{- with .env }}
          env:
            {{- range $key, $value := . }}
            - name: {{ $key }}
              value: {{ $value | quote }}
            {{- end }}
          {{- end }}
          readinessProbe:
            tcpSocket: { port: {{ .port }} }
            periodSeconds: 3
          resources:
            {{- toYaml .root.Values.resources.backing | nindent 12 }}
          volumeMounts:
            - { name: data, mountPath: {{ .dataPath }} }
            {{- if .seed }}
            - { name: seed, mountPath: /docker-entrypoint-initdb.d }
            {{- end }}
      volumes:
        - { name: data, emptyDir: {} }
        {{- if .seed }}
        - { name: seed, configMap: { name: {{ .name }}-seed } }
        {{- end }}
---
apiVersion: v1
kind: Service
metadata:
  name: {{ .name }}
  namespace: {{ include "env.namespace" .root }}
  labels:
    {{- include "env.labels" .root | nindent 4 }}
spec:
  selector: { component: {{ .name }} }
  ports: [{ port: {{ .port }} }]
{{- if .seed }}
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: {{ .name }}-seed
  namespace: {{ include "env.namespace" .root }}
  labels:
    {{- include "env.labels" .root | nindent 4 }}
data:
  {{- toYaml .seed | nindent 2 }}
{{- end }}
{{- end }}
