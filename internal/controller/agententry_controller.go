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

	"github.com/go-logr/logr"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	v1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry"
)

// AgentEntryReconciler реализует reconciler для CRD AgentEntry.
type AgentEntryReconciler struct {
	client.Client
	Log  logr.Logger
	Repo agententry.Repository
}

// NewAgentEntryReconciler создаёт новый AgentEntryReconciler.
func NewAgentEntryReconciler(c client.Client, log logr.Logger, repo agententry.Repository) *AgentEntryReconciler {
	return &AgentEntryReconciler{Client: c, Log: log, Repo: repo}
}

// +kubebuilder:rbac:groups=ai.synapse.sber,resources=agententries,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=ai.synapse.sber,resources=agententries/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=ai.synapse.sber,resources=agententries/finalizers,verbs=update

// Reconcile обрабатывает события AgentEntry
func (r *AgentEntryReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var obj v1alpha2.AgentEntry
	if err := r.Get(ctx, req.NamespacedName, &obj); err != nil {
		if apierrors.IsNotFound(err) {
			key := req.Namespace + "/" + req.Name
			if dErr := r.Repo.Delete(ctx, key); dErr != nil {
				r.Log.Error(dErr, "не удалось удалить из репозитория", "key", key)
				return ctrl.Result{}, dErr
			}
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	key := req.Namespace + "/" + req.Name

	// Объект помечен на удаление — удаляем из репозитория.
	if obj.DeletionTimestamp != nil {
		if err := r.Repo.Delete(ctx, key); err != nil {
			r.Log.Error(err, "не удалось удалить из репозитория", "key", key)
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	// Создание / обновление.
	if err := r.Repo.Upsert(ctx, key, obj); err != nil {
		obj.Status = v1alpha2.AgentEntryStatus{
			Phase:              v1alpha2.AgentEntryPhaseFailed,
			Message:            err.Error(),
			ObservedGeneration: obj.Generation,
		}
		if sErr := r.Status().Update(ctx, &obj); sErr != nil {
			r.Log.Error(sErr, "не удалось обновить статус", "key", key)
		}
		return ctrl.Result{}, err
	}

	obj.Status = v1alpha2.AgentEntryStatus{
		Phase:              v1alpha2.AgentEntryPhaseProcessed,
		Message:            "",
		ObservedGeneration: obj.Generation,
	}
	if sErr := r.Status().Update(ctx, &obj); sErr != nil {
		r.Log.Error(sErr, "не удалось обновить статус", "key", key)
		return ctrl.Result{}, sErr
	}

	return ctrl.Result{}, nil
}

// SetupWithManager регистрирует контроллер в менеджере с фильтром по namespaces.
func (r *AgentEntryReconciler) SetupWithManager(mgr ctrl.Manager, namespaces []string) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha2.AgentEntry{}).
		WithEventFilter(predicate.NewPredicateFuncs(func(obj client.Object) bool {
			return slices.Contains(namespaces, obj.GetNamespace())
		})).
		Named("agententry").
		Complete(r)
}
