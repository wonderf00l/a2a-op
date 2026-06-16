/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"
	"slices"

	"github.com/rs/zerolog"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	v1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/search"

	"github.com/prometheus/client_golang/prometheus"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

// AgentEntryReconciler реализует reconciler для CRD AgentEntry.
type AgentEntryReconciler struct {
	client.Client
	Log    zerolog.Logger
	Repo   agententry.Repository
	Search *search.Service
}

// NewAgentEntryReconciler создаёт новый AgentEntryReconciler.
func NewAgentEntryReconciler(c client.Client, log zerolog.Logger, repo agententry.Repository, searchSvc *search.Service) *AgentEntryReconciler {
	return &AgentEntryReconciler{Client: c, Log: log, Repo: repo, Search: searchSvc}
}

var (
	agentsTotal = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "registry_agents_total",
			Help: "Total number of active agent cards stored in the registry memory cache",
		},
	)
)

func init() {
	metrics.Registry.MustRegister(agentsTotal)
}

// +kubebuilder:rbac:groups=ai.synapse.sber,resources=agententries,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=ai.synapse.sber,resources=agententries/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=ai.synapse.sber,resources=agententries/finalizers,verbs=update

// Reconcile обрабатывает события AgentEntry
func (r *AgentEntryReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := r.Log.With().Str("key", req.NamespacedName.String()).Logger()
	log.Info().Msg("начало реконсиляции")

	var obj v1alpha2.AgentEntry
	if err := r.Get(ctx, req.NamespacedName, &obj); err != nil {
		if apierrors.IsNotFound(err) {
			key := req.Namespace + "/" + req.Name

			log.Info().Msg("объект не найден в k8s, удаляем из репозитория")

			existing, ok, _ := r.Repo.GetByNsName(ctx, key)
			if dErr := r.Repo.Delete(ctx, key); dErr != nil {
				log.Error().Err(dErr).Msg("не удалось удалить из репозитория")
				return ctrl.Result{}, dErr
			}

			if ok {
				r.Search.DeleteAgent(existing.Spec.AgentId)
			}

			log.Info().Msg("объект удалён из репозитория")

			if entries, err := r.Repo.List(ctx); err == nil {
				agentsTotal.Set(float64(len(entries)))
			}

			return ctrl.Result{}, nil
		}

		return ctrl.Result{}, err
	}

	key := req.Namespace + "/" + req.Name

	// Объект помечен на удаление — удаляем из репозитория.
	if obj.DeletionTimestamp != nil {
		log.Info().Msg("объект помечен на удаление, удаляем из репозитория")

		if err := r.Repo.Delete(ctx, key); err != nil {
			log.Error().Err(err).Msg("не удалось удалить из репозитория")
			return ctrl.Result{}, err
		}

		r.Search.DeleteAgent(obj.Spec.AgentId)

		log.Info().Msg("объект удалён из репозитория")
		if entries, err := r.Repo.List(ctx); err == nil {
			agentsTotal.Set(float64(len(entries)))
		}
		return ctrl.Result{}, nil
	}

	// Создание / обновление.
	log.Info().Msg("сохраняем объект в репозиторий")
	log.Trace().Interface("object", obj).Msg("содержимое объекта")

	if err := r.Repo.Upsert(ctx, key, obj); err != nil {
		log.Error().Err(err).Msg("не удалось сохранить объект в репозиторий")
		obj.Status = v1alpha2.AgentEntryStatus{
			Phase:              v1alpha2.AgentEntryPhaseFailed,
			Message:            err.Error(),
			ObservedGeneration: obj.Generation,
		}

		if sErr := r.Status().Update(ctx, &obj); sErr != nil {
			log.Error().Err(sErr).Msg("не удалось обновить статус")
		}

		return ctrl.Result{}, err
	}

	r.Search.UpsertAgent(obj)

	obj.Status = v1alpha2.AgentEntryStatus{
		Phase:              v1alpha2.AgentEntryPhaseStored,
		ObservedGeneration: obj.Generation,
	}

	if sErr := r.Status().Update(ctx, &obj); sErr != nil {
		log.Error().Err(sErr).Msg("не удалось обновить статус")

		return ctrl.Result{}, sErr
	}

	log.Info().Str("phase", string(obj.Status.Phase)).Msg("реконсиляция завершена")

	if entries, err := r.Repo.List(ctx); err == nil {
		agentsTotal.Set(float64(len(entries)))
	}

	return ctrl.Result{}, nil
}

// SetupWithManager регистрирует контроллер в менеджере с фильтром по namespaces.
func (r *AgentEntryReconciler) SetupWithManager(mgr ctrl.Manager, namespaces []string) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha2.AgentEntry{}).
		WithEventFilter(predicate.And(
			predicate.GenerationChangedPredicate{},
			predicate.NewPredicateFuncs(func(obj client.Object) bool {
				return slices.Contains(namespaces, obj.GetNamespace())
			}),
		)).
		Named("agententry").
		Complete(r)
}
