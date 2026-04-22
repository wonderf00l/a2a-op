{{/*
Имя чарта.
*/}}
{{- define "istio-egress.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Полное имя релиза.
*/}}
{{- define "istio-egress.fullname" -}}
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
Стандартный набор Helm-меток.
*/}}
{{- define "istio-egress.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "istio-egress.selectorLabels" . }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Метки для selector.
*/}}
{{- define "istio-egress.selectorLabels" -}}
app.kubernetes.io/name: {{ include "istio-egress.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Имя ServiceAccount.
*/}}
{{- define "istio-egress.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "istio-egress.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
FQDN сервиса egress gateway — локальный сервис в namespace релиза.
*/}}
{{- define "istio-egress.egressGatewayHost" -}}
{{- printf "%s.%s.svc.cluster.local" (include "istio-egress.fullname" .) .Release.Namespace }}
{{- end }}
