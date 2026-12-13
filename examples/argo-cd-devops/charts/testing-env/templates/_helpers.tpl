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

{{- /* The Job that sets up (action "setup") or drops (action "drop") the environment's
       databases and vhost on the shared servers. Args: root, action, postgres and mongo (the
       services that use each), rabbitmq ("true" or empty). */ -}}
{{- define "env.provisioner" -}}
{{- $root := .root }}
{{- $setup := eq .action "setup" }}
{{- $env := list
      (dict "name" "ENV_NAME" "value" $root.Values.name)
      (dict "name" "POSTGRES_SERVICES" "value" (join " " .postgres))
      (dict "name" "MONGO_SERVICES" "value" (join " " .mongo))
      (dict "name" "RABBITMQ" "value" .rabbitmq)
      (dict "name" "POSTGRES_HOST" "value" $root.Values.servers.postgres)
      (dict "name" "MONGO_HOST" "value" $root.Values.servers.mongo)
      (dict "name" "RABBITMQ_HOST" "value" $root.Values.servers.rabbitmq)
      (dict "name" "KEY" "valueFrom" (dict "secretKeyRef" (dict "name" "admin" "key" "key"))) }}
{{- $steps := list }}
{{- if or (not $setup) .postgres }}
{{- $steps = append $steps (dict "name" "postgres" "image" $root.Values.images.postgres "seeds" .postgres
      "secret" "postgres-password" "command" (printf "sh /scripts/postgres.sh %s" .action)) }}
{{- end }}
{{- if or (not $setup) .mongo }}
{{- $steps = append $steps (dict "name" "mongo" "image" $root.Values.images.mongo "seeds" .mongo
      "secret" "mongo-password" "command" (printf "sh /scripts/mongo.sh %s" .action)) }}
{{- end }}
{{- $last := printf "sh /scripts/rabbitmq.sh %s" .action }}
{{- if $setup }}
{{- $last = ternary (printf "%s && sh /scripts/secret.sh" $last) "sh /scripts/secret.sh" (eq .rabbitmq "true") }}
{{- end -}}
apiVersion: batch/v1
kind: Job
metadata:
  name: env-{{ $root.Values.name }}-{{ .action }}
  namespace: shared
  labels:
    {{- include "env.labels" $root | nindent 4 }}
  annotations:
    {{- if $setup }}
    argocd.argoproj.io/hook: Sync
    argocd.argoproj.io/sync-wave: "-1"
    argocd.argoproj.io/hook-delete-policy: BeforeHookCreation,HookSucceeded
    {{- else }}
    argocd.argoproj.io/hook: PostDelete
    argocd.argoproj.io/hook-delete-policy: BeforeHookCreation,HookSucceeded
    {{- end }}
spec:
  backoffLimit: 1 # Argo CD retries the sync too
  activeDeadlineSeconds: 600
  template:
    metadata:
      labels:
        {{- include "env.labels" $root | nindent 8 }}
    spec:
      serviceAccountName: provisioner
      automountServiceAccountToken: {{ $setup }} # only secret.sh talks to Kubernetes
      enableServiceLinks: false
      restartPolicy: Never
      {{- if $steps }}
      initContainers:
        {{- range $steps }}
        - name: {{ .name }}
          image: {{ .image }}
          command: [sh, -c, {{ .command | quote }}]
          env:
            {{- toYaml $env | nindent 12 }}
            - name: {{ upper .name }}_ADMIN_PASSWORD
              valueFrom: { secretKeyRef: { name: admin, key: {{ .secret }} } }
          resources:
            {{- toYaml $root.Values.resources.provisioner | nindent 12 }}
          volumeMounts:
            - { name: scripts, mountPath: /scripts }
            {{- $kind := .name }}
            {{- range .seeds }}
            {{- if (include "env.seed" (dict "root" $root "service" . "kind" $kind)) }}
            - { name: {{ $kind }}-{{ . }}, mountPath: /seeds/{{ . }} }
            {{- end }}
            {{- end }}
        {{- end }}
      {{- end }}
      containers:
        - name: {{ ternary "rabbitmq" "secret" (eq .rabbitmq "true") }}
          image: {{ $root.Values.images.curl }}
          command: [sh, -c, {{ $last | quote }}]
          env:
            {{- toYaml $env | nindent 12 }}
            - name: RABBITMQ_ADMIN_PASSWORD
              valueFrom: { secretKeyRef: { name: admin, key: rabbitmq-password } }
          resources:
            {{- toYaml $root.Values.resources.provisioner | nindent 12 }}
          volumeMounts:
            - { name: scripts, mountPath: /scripts }
      volumes:
        - { name: scripts, configMap: { name: provisioner-scripts } }
        {{- range $steps }}
        {{- $kind := .name }}
        {{- range .seeds }}
        {{- if (include "env.seed" (dict "root" $root "service" . "kind" $kind)) }}
        - { name: {{ $kind }}-{{ . }}, configMap: { name: env-{{ $root.Values.name }}-{{ . }}-{{ $kind }}-seed } }
        {{- end }}
        {{- end }}
        {{- end }}
{{- end }}

{{- /* "true" if the service (arg service) has seeds for the server (arg kind), otherwise empty */ -}}
{{- define "env.seed" -}}
{{- range .root.Values.services }}
{{- if eq .name $.service }}{{ with index . $.kind }}{{ if .seed }}true{{ end }}{{ end }}{{ end }}
{{- end }}
{{- end }}
