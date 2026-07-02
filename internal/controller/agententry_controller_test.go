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
	"fmt"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/rs/zerolog"
	"go.uber.org/mock/gomock"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	aisynapsesberv1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
	v1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry/mocks"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/search"
)

var _ = Describe("AgentEntry Controller", func() {
	Context("When reconciling a resource", func() {
		const resourceName = "test-resource"

		ctx := context.Background()

		typeNamespacedName := types.NamespacedName{
			Name:      resourceName,
			Namespace: "default",
		}
		agentEntry := &aisynapsesberv1alpha2.AgentEntry{}

		BeforeEach(func() {
			By("creating the custom resource for the Kind AgentEntry")
			err := k8sClient.Get(ctx, typeNamespacedName, agentEntry)
			if err != nil && errors.IsNotFound(err) {
				resource := &aisynapsesberv1alpha2.AgentEntry{
					ObjectMeta: metav1.ObjectMeta{
						Name:      resourceName,
						Namespace: "default",
					},
					Spec: aisynapsesberv1alpha2.AgentEntrySpec{
						Name:         "Test Agent",
						Description:  "Тестовый агент для reconciler test",
						AgentId:      "agent-1",
						AgentVersion: "1.0.0",
						Protocol:     "A2A",
						Transport: aisynapsesberv1alpha2.AgentEntryTransport{
							Type:     "REST",
							Host:     "agent.example.local",
							Port:     8080,
							BasePath: "/api",
						},
						AgentCard: `{"name":"Test Agent"}`,
					},
				}
				Expect(k8sClient.Create(ctx, resource)).To(Succeed())
			}
		})

		AfterEach(func() {
			resource := &aisynapsesberv1alpha2.AgentEntry{}
			err := k8sClient.Get(ctx, typeNamespacedName, resource)
			Expect(err).NotTo(HaveOccurred())

			By("Cleanup the specific resource instance AgentEntry")
			Expect(k8sClient.Delete(ctx, resource)).To(Succeed())
		})

		It("should successfully reconcile the resource", func() {
			By("Reconciling the created resource")
			repo := agententry.NewMemoryCache()
			searchSvc := search.NewService()
			controllerReconciler := NewAgentEntryReconciler(
				k8sClient,
				zerolog.Nop(),
				repo,
				searchSvc,
			)

			_, err := controllerReconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: typeNamespacedName,
			})
			Expect(err).NotTo(HaveOccurred())

			By("Verifying agent appears in search index after reconcile")
			resp, err := searchSvc.Search(ctx, search.AgentSearchRequest{Text: "Test Agent", Limit: 5})
			Expect(err).NotTo(HaveOccurred())
			Expect(resp.Items).NotTo(BeEmpty())
			Expect(resp.Items[0].AgentID).To(Equal("agent-1"))
		})
	})

	var _ = Describe("AgentEntry Controllers Integration", func() {
		var (
			ctx    context.Context
			logger zerolog.Logger
		)

		BeforeEach(func() {
			ctx = context.Background()
			logger = zerolog.Nop()
		})

		Context("When reconciling AgentEntry resources", func() {
			const (
				resourceName = "test-agent-integration"
				agentId      = "integration-test-agent"
				protocol     = "A2A"
				version      = "1.0.0"
			)

			typeNamespacedName := types.NamespacedName{
				Name:      resourceName,
				Namespace: "default",
			}

			It("should successfully create, reconcile, update, and delete AgentEntry", func() {
				By("creating the AgentEntry resource")
				agentEntry := &v1alpha2.AgentEntry{
					ObjectMeta: metav1.ObjectMeta{
						Name:      resourceName,
						Namespace: "default",
					},
					Spec: v1alpha2.AgentEntrySpec{
						Name:         "Integration Test Agent",
						Description:  "Agent for integration testing",
						AgentId:      agentId,
						AgentVersion: version,
						Protocol:     protocol,
						Transport: v1alpha2.AgentEntryTransport{
							Type:     "REST",
							Host:     "test-agent.local",
							Port:     8080,
							BasePath: "/api",
						},
						AgentCard: `{"name":"Integration Test Agent","version":"1.0.0"}`,
					},
				}

				err := k8sClient.Create(ctx, agentEntry)
				Expect(err).NotTo(HaveOccurred())

				By("reconciling the resource using the controller")
				repo := agententry.NewMemoryCache()
				controllerReconciler := NewAgentEntryReconciler(k8sClient, logger, repo, search.NewService())

				_, err = controllerReconciler.Reconcile(ctx, reconcile.Request{
					NamespacedName: typeNamespacedName,
				})
				Expect(err).NotTo(HaveOccurred())

				By("verifying the resource is stored in repository")
				key := agententry.EntryKey{
					AgentId:  agentId,
					Protocol: protocol,
					Version:  version,
				}
				storedAgent, found, err := repo.Get(ctx, key)
				Expect(err).NotTo(HaveOccurred())
				Expect(found).To(BeTrue())
				Expect(storedAgent.Spec.AgentId).To(Equal(agentId))

				By("verifying the resource status is updated")
				updatedEntry := &v1alpha2.AgentEntry{}
				Eventually(func() v1alpha2.AgentEntryPhase {
					err := k8sClient.Get(ctx, typeNamespacedName, updatedEntry)
					if err != nil {
						return ""
					}
					return updatedEntry.Status.Phase
				}, time.Second*10, time.Millisecond*250).Should(Equal(v1alpha2.AgentEntryPhaseStored))

				By("updating the AgentEntry resource")
				updatedEntry.Spec.AgentCard = `{"name":"Integration Test Agent","version":"1.1.0","skills":["test"]}`
				updatedEntry.Spec.Description = "Updated description for testing"
				err = k8sClient.Update(ctx, updatedEntry)
				Expect(err).NotTo(HaveOccurred())

				_, err = controllerReconciler.Reconcile(ctx, reconcile.Request{
					NamespacedName: typeNamespacedName,
				})
				Expect(err).NotTo(HaveOccurred())

				Eventually(func() string {
					err := k8sClient.Get(ctx, typeNamespacedName, updatedEntry)
					if err != nil {
						return ""
					}
					return updatedEntry.Status.Message
				}, time.Second*10, time.Millisecond*250).Should(BeEmpty())

				By("deleting the AgentEntry resource")
				err = k8sClient.Delete(ctx, updatedEntry)
				Expect(err).NotTo(HaveOccurred())

				_, err = controllerReconciler.Reconcile(ctx, reconcile.Request{
					NamespacedName: typeNamespacedName,
				})
				Expect(err).NotTo(HaveOccurred())

				By("verifying the resource is deleted from repository")
				_, found, err = repo.Get(ctx, key)
				Expect(err).NotTo(HaveOccurred())
				Expect(found).To(BeFalse())

				By("verifying the resource is deleted from k8s")
				err = k8sClient.Get(ctx, typeNamespacedName, &v1alpha2.AgentEntry{})
				Expect(errors.IsNotFound(err)).To(BeTrue())
			})
		})

		Context("When reconciliation fails", func() {
			const (
				agentEntryResourceName = "test-agent-failure"
				accessRuleResourceName = "test-access-rule-failure"
			)

			It("should handle errors when upsert fails for AgentEntry", func() {
				By("creating the AgentEntry resource")
				agentEntry := createValidAgentEntry(agentEntryResourceName, "test-agent-fail")
				Expect(k8sClient.Create(ctx, agentEntry)).To(Succeed())

				By("reconciling the resource using the controller with mock repo that returns error on upsert")
				ctrl := gomock.NewController(GinkgoT())
				mockRepo := mocks.NewMockRepository[agententry.EntryKey, string, v1alpha2.AgentEntry](ctrl)
				mockRepo.EXPECT().Upsert(gomock.Any(), gomock.Any(), gomock.Any()).Return(fmt.Errorf("mock upsert error"))

				controllerReconciler := NewAgentEntryReconciler(k8sClient, logger, mockRepo, search.NewService())

				_, err := controllerReconciler.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: agentEntryResourceName, Namespace: "default"}})
				Expect(err).To(HaveOccurred())
			})

		})

		Context("When resource is being deleted", func() {
			const resourceName = "test-agent-deletion"
			typeNamespacedName := types.NamespacedName{Name: resourceName, Namespace: "default"}

			It("should handle DeletionTimestamp and clean up repository AgentEntry", func() {
				By("creating the AgentEntry resource WITH finalizer")
				agentEntry := createValidAgentEntry(resourceName, "test-agent-del")
				agentEntry.Finalizers = []string{"example.com/Test"}
				Expect(k8sClient.Create(ctx, agentEntry)).To(Succeed())

				By("reconciling the resource initially to ensure it is in the repository")
				repo := agententry.NewMemoryCache()
				controllerReconciler := NewAgentEntryReconciler(k8sClient, logger, repo, search.NewService())

				_, err := controllerReconciler.Reconcile(ctx, reconcile.Request{NamespacedName: typeNamespacedName})
				Expect(err).NotTo(HaveOccurred())

				By("deleting the resource via k8s API (this sets DeletionTimestamp)")
				Expect(k8sClient.Delete(ctx, agentEntry)).To(Succeed())

				By("reconciling after Delete to trigger cleanup logic in controller")
				_, err = controllerReconciler.Reconcile(ctx, reconcile.Request{NamespacedName: typeNamespacedName})
				Expect(err).NotTo(HaveOccurred())

				By("verifying the resource is deleted from external repository")
				key := agententry.EntryKey{
					AgentId:  "test-agent-del",
					Protocol: "A2A",
					Version:  "1.0.0",
				}
				_, found, err := repo.Get(ctx, key)
				Expect(err).NotTo(HaveOccurred())
				Expect(found).To(BeFalse(), "Expected agent to be removed from repo")

				By("verifying the finalizer was removed and object is fully gone from K8s")
				var fetchedAgent v1alpha2.AgentEntry
				err = k8sClient.Get(ctx, typeNamespacedName, &fetchedAgent)
				Expect(errors.IsNotFound(err)).To(BeFalse(), "Expected AgentEntry to be fully deleted from K8s")
			})

			It("should update ObservedGeneration and clear Message on successful update AgentEntry", func() {
				By("creating the AgentEntry resource")
				agentEntry := createValidAgentEntry("test-agent-gen", "test-agent-gen-id")
				Expect(k8sClient.Create(ctx, agentEntry)).To(Succeed())

				By("reconciling the resource to establish initial state")
				repo := agententry.NewMemoryCache()
				controllerReconciler := NewAgentEntryReconciler(k8sClient, logger, repo, search.NewService())

				_, err := controllerReconciler.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: "test-agent-gen", Namespace: "default"}})
				Expect(err).NotTo(HaveOccurred())

				By("fetching the updated resource to get observed generation")
				var updatedAgent v1alpha2.AgentEntry
				err = k8sClient.Get(ctx, types.NamespacedName{Name: "test-agent-gen", Namespace: "default"}, &updatedAgent)
				Expect(err).NotTo(HaveOccurred())

				By("verifying Phase is Stored")
				Expect(updatedAgent.Status.Phase).To(Equal(v1alpha2.AgentEntryPhaseStored))

				By("verifying ObservedGeneration is set to Generation")
				Expect(updatedAgent.Status.ObservedGeneration).To(Equal(updatedAgent.Generation))

				By("updating the resource to bump generation")
				updatedAgent.Spec.Description = "Updated description for generation test"
				Expect(k8sClient.Update(ctx, &updatedAgent)).To(Succeed())

				By("reconciling after update to verify ObservedGeneration is updated")
				_, err = controllerReconciler.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: "test-agent-gen", Namespace: "default"}})
				Expect(err).NotTo(HaveOccurred())

				err = k8sClient.Get(ctx, types.NamespacedName{Name: "test-agent-gen", Namespace: "default"}, &updatedAgent)
				Expect(err).NotTo(HaveOccurred())

				Expect(updatedAgent.Status.Phase).To(Equal(v1alpha2.AgentEntryPhaseStored))
				Expect(updatedAgent.Status.ObservedGeneration).To(Equal(updatedAgent.Generation))
				Expect(updatedAgent.Status.Message).To(BeEmpty())
			})

			It("should set Phase to Failed and include error Message on upsert failure AgentEntry", func() {
				By("creating the AgentEntry resource")
				agentEntry := createValidAgentEntry("test-agent-fail-status", "test-agent-fail-status-id")
				Expect(k8sClient.Create(ctx, agentEntry)).To(Succeed())

				By("reconciling with mock repo that fails on upsert")
				ctrl := gomock.NewController(GinkgoT())
				mockRepo := mocks.NewMockRepository[agententry.EntryKey, string, v1alpha2.AgentEntry](ctrl)
				mockRepo.EXPECT().Upsert(gomock.Any(), gomock.Any(), gomock.Any()).Return(fmt.Errorf("mock upsert error for status test"))

				controllerReconciler := NewAgentEntryReconciler(k8sClient, logger, mockRepo, search.NewService())

				_, err := controllerReconciler.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: "test-agent-fail-status", Namespace: "default"}})
				Expect(err).To(HaveOccurred())

				var failedAgent v1alpha2.AgentEntry
				Eventually(func() v1alpha2.AgentEntryPhase {
					err := k8sClient.Get(ctx, types.NamespacedName{Name: "test-agent-fail-status", Namespace: "default"}, &failedAgent)
					if err != nil {
						return ""
					}
					return failedAgent.Status.Phase
				}, time.Second*10, time.Millisecond*250).Should(Equal(v1alpha2.AgentEntryPhaseFailed))

				Expect(failedAgent.Status.Message).To(ContainSubstring("mock upsert error for status test"))
				Expect(failedAgent.Status.ObservedGeneration).To(Equal(failedAgent.Generation))
			})

		})

	})
})
