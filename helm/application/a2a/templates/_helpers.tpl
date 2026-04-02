{{/*
Expand the name of the chart.
*/}}
{{- define "a2a.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
We truncate at 63 chars because some Kubernetes name fields are limited to this (by the DNS naming spec).
If release name contains chart name it will be used as a full name.
*/}}
{{- define "a2a.fullname" -}}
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
Create chart name and version as used by the chart label.
*/}}
{{- define "a2a.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "a2a.labels" -}}
helm.sh/chart: {{ include "a2a.chart" . }}
{{ include "a2a.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*

{{/*
Selector labels
*/}}
{{- define "a2a.selectorLabels" -}}
app.kubernetes.io/name: {{ include "a2a.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}


{{/*
Select containerOrchestrationSystem
*/}}
{{- define "a2a.containerOrchestrationSystem" -}}
{{- default "k8s" .Values.global.containerOrchestrationSystem }}
{{- end }}

{{/*
Helper для замены property placeholders в yaml DSL роута на значения из .properties файла 
*/}}
{{- define "replacePlaceholders" -}}
{{- $template := index . 0 -}}
{{- $replacements := index . 1 -}}
{{- range $key, $val := $replacements -}}
  {{- $placeholder := printf "{{%s}}" $key -}}
  {{- $template = $template | replace $placeholder (toString $val) -}}  
{{- end -}}
{{- $template }}
{{- end }}
