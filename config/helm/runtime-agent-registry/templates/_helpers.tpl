{{/*
Имя чарта (из .Chart.Name или nameOverride).
*/}}
{{- define "runtime-agent-registry.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Полное имя релиза. Если fullnameOverride задан — используется он.
Иначе строится как "<release>-<chart>", обрезается до 63 символов.
*/}}
{{- define "runtime-agent-registry.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Строка chart-label вида "runtime-agent-registry-0.1.0".
*/}}
{{- define "runtime-agent-registry.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Стандартный набор Helm-меток для всех ресурсов чарта.
*/}}
{{- define "runtime-agent-registry.labels" -}}
helm.sh/chart: {{ include "runtime-agent-registry.chart" . }}
{{ include "runtime-agent-registry.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Метки для selector (matchLabels в Deployment и Service).
*/}}
{{- define "runtime-agent-registry.selectorLabels" -}}
app.kubernetes.io/name: {{ include "runtime-agent-registry.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Имя ServiceAccount. Если serviceAccount.name задан — используется оно,
иначе — полное имя релиза. Если serviceAccount.create=false и name не задан — "default".
*/}}
{{- define "runtime-agent-registry.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "runtime-agent-registry.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
Полная ссылка на образ контейнера вида "registry/registry_path@sha256:sha256".
*/}}
{{- define "runtime-agent-registry.image" -}}
{{- if and .Values.sha256 (not (eq .Values.sha256 "placeholder")) -}}
{{- printf "%s%s@%s" .Values.registry .Values.registry_path .Values.sha256 -}}
{{- else -}}
{{- printf "%s%s" .Values.registry .Values.registry_path -}}
{{- end -}}
{{- end }}
