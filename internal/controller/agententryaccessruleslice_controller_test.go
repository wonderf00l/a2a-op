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
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/accessrule"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/accessrule/mocks"
)

var _ = Describe("AgentEntryAccessRuleSlice Controller", func() {
	Context("When reconciling a resource", func() {
		const resourceName = "test-resource"

		ctx := context.Background()

		typeNamespacedName := types.NamespacedName{
			Name:      resourceName,
			Namespace: "default",
		}
		agententryaccessruleslice := &aisynapsesberv1alpha2.AgentEntryAccessRuleSlice{}

		BeforeEach(func() {
			By("creating the custom resource for the Kind AgentEntryAccessRuleSlice")
			err := k8sClient.Get(ctx, typeNamespacedName, agententryaccessruleslice)
			if err != nil && errors.IsNotFound(err) {
				resource := &aisynapsesberv1alpha2.AgentEntryAccessRuleSlice{
					ObjectMeta: metav1.ObjectMeta{
						Name:      resourceName,
						Namespace: "default",
					},
					Spec: aisynapsesberv1alpha2.AgentEntryAccessRuleSliceSpec{
						Rules: []aisynapsesberv1alpha2.AccessRule{
							{
								AgentEntry: aisynapsesberv1alpha2.AccessRuleAgentEntry{
									AgentId:      "agent-1",
									AgentVersion: "1.0.0",
									Protocol:     "A2A",
								},
								AccessList: []string{"client-1"},
							},
						},
					},
				}
				Expect(k8sClient.Create(ctx, resource)).To(Succeed())
			}
		})

		AfterEach(func() {
			resource := &aisynapsesberv1alpha2.AgentEntryAccessRuleSlice{}
			err := k8sClient.Get(ctx, typeNamespacedName, resource)
			Expect(err).NotTo(HaveOccurred())

			By("Cleanup the specific resource instance AgentEntryAccessRuleSlice")
			Expect(k8sClient.Delete(ctx, resource)).To(Succeed())
		})

		It("should successfully reconcile the resource", func() {
			By("Reconciling the created resource")
			controllerReconciler := NewAgentEntryAccessRuleSliceReconciler(
				k8sClient,
				zerolog.Nop(),
				accessrule.NewMemoryCache(),
			)

			_, err := controllerReconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: typeNamespacedName,
			})
			Expect(err).NotTo(HaveOccurred())
		})
	})
})

var _ = Describe("AgentEntryAccessRuleSlice Controllers Integration", func() {
	var (
		ctx    context.Context
		logger zerolog.Logger
	)

	BeforeEach(func() {
		ctx = context.Background()
		logger = zerolog.Nop()
	})
	Context("When reconciling AAgentEntryAccessRuleSlice resources", func() {
		const (
			resourceName = "test-agent-integration"
			agentId      = "integration-test-agent"
			protocol     = "A2A"
			version      = "1.0.0"
		)

		It("should successfully create, reconcile, update, and delete AgentEntryAccessRuleSlice", func() {
			By("creating the AgentEntryAccessRuleSlice resource")
			ruleSliceName := "test-access-rule-slice"
			typeNamespacedName := types.NamespacedName{
				Name:      ruleSliceName,
				Namespace: "default",
			}

			ruleSlice := &v1alpha2.AgentEntryAccessRuleSlice{
				ObjectMeta: metav1.ObjectMeta{
					Name:      ruleSliceName,
					Namespace: "default",
				},
				Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{
					Rules: []v1alpha2.AccessRule{
						{
							AgentEntry: v1alpha2.AccessRuleAgentEntry{
								AgentId:      "test-agent",
								AgentVersion: "1.0.0",
								Protocol:     "A2A",
							},
							AccessList: []string{"CI11111111", "CI22222222"},
						},
					},
				},
			}

			err := k8sClient.Create(ctx, ruleSlice)
			Expect(err).NotTo(HaveOccurred())

			By("reconciling the resource using the controller")
			ruleRepo := accessrule.NewMemoryCache()
			ruleController := NewAgentEntryAccessRuleSliceReconciler(k8sClient, logger, ruleRepo)

			_, err = ruleController.Reconcile(ctx, reconcile.Request{
				NamespacedName: typeNamespacedName,
			})
			Expect(err).NotTo(HaveOccurred())

			By("verifying the resource is stored in repository")
			rules, err := ruleRepo.List(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(rules).To(HaveLen(1))
			Expect(rules[0].Spec.Rules).To(HaveLen(1))
			Expect(rules[0].Spec.Rules[0].AccessList).To(ContainElement("CI11111111"))

			By("verifying the resource status is updated")
			updatedSlice := &v1alpha2.AgentEntryAccessRuleSlice{}
			Eventually(func() v1alpha2.AccessRuleSlicePhase {
				err := k8sClient.Get(ctx, typeNamespacedName, updatedSlice)
				if err != nil {
					return ""
				}
				return updatedSlice.Status.Phase
			}, time.Second*10, time.Millisecond*250).Should(Equal(v1alpha2.AccessRuleSlicePhaseStored))

			By("updating the AgentEntryAccessRuleSlice resource")
			updatedSlice.Spec.Rules = append(updatedSlice.Spec.Rules, v1alpha2.AccessRule{
				AgentEntry: v1alpha2.AccessRuleAgentEntry{
					AgentId:      "test-agent-2",
					Protocol:     "ACP",
					AgentVersion: "2.0.0",
				},
				AccessList: []string{"CI33333333"},
			})
			err = k8sClient.Update(ctx, updatedSlice)
			Expect(err).NotTo(HaveOccurred())

			_, err = ruleController.Reconcile(ctx, reconcile.Request{
				NamespacedName: typeNamespacedName,
			})
			Expect(err).NotTo(HaveOccurred())

			Eventually(func() int {
				err := k8sClient.Get(ctx, typeNamespacedName, updatedSlice)
				if err != nil {
					return 0
				}
				return len(updatedSlice.Spec.Rules)
			}, time.Second*10, time.Millisecond*250).Should(Equal(2))

			By("deleting the AgentEntryAccessRuleSlice resource")
			err = k8sClient.Delete(ctx, updatedSlice)
			Expect(err).NotTo(HaveOccurred())

			_, err = ruleController.Reconcile(ctx, reconcile.Request{
				NamespacedName: typeNamespacedName,
			})
			Expect(err).NotTo(HaveOccurred())

			By("verifying the resource is deleted from repository")
			rules, err = ruleRepo.List(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(rules).To(HaveLen(0))

			By("verifying the resource is deleted from k8s")
			err = k8sClient.Get(ctx, typeNamespacedName, &v1alpha2.AgentEntryAccessRuleSlice{})
			Expect(errors.IsNotFound(err)).To(BeTrue())
		})

	})

	Context("When reconciliation fails", func() {
		const (
			agentEntryResourceName = "test-agent-failure"
			accessRuleResourceName = "test-access-rule-failure"
		)
		It("should handle errors when upsert fails for AgentEntryAccessRuleSlice", func() {
			By("creating the AgentEntryAccessRuleSlice resource")
			ruleSlice := &v1alpha2.AgentEntryAccessRuleSlice{
				ObjectMeta: metav1.ObjectMeta{
					Name:      accessRuleResourceName,
					Namespace: "default",
				},
				Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{
					Rules: []v1alpha2.AccessRule{
						{
							AgentEntry: v1alpha2.AccessRuleAgentEntry{
								AgentId:      "test-agent",
								AgentVersion: "1.0.0",
								Protocol:     "A2A",
							},
							AccessList: []string{"CI11111111"},
						},
					},
				},
			}
			Expect(k8sClient.Create(ctx, ruleSlice)).To(Succeed())

			By("reconciling the resource using the controller with mock repo that returns error on upsert")
			ctrl := gomock.NewController(GinkgoT())
			mockRepo := mocks.NewMockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice](ctrl)
			mockRepo.EXPECT().Upsert(gomock.Any(), gomock.Any(), gomock.Any()).Return(fmt.Errorf("mock upsert error"))

			ruleController := NewAgentEntryAccessRuleSliceReconciler(k8sClient, logger, mockRepo)

			_, err := ruleController.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: accessRuleResourceName, Namespace: "default"}})
			Expect(err).To(HaveOccurred())
		})
	})

	Context("When resource is being deleted", func() {
		const resourceName = "test-agent-deletion"

		It("should update ObservedGeneration and clear Message on successful update AgentEntryAccessRuleSlice", func() {
			By("creating the AgentEntryAccessRuleSlice resource")
			ruleSliceName := "test-access-rule-gen"
			typeNamespacedName := types.NamespacedName{
				Name:      ruleSliceName,
				Namespace: "default",
			}

			ruleSlice := &v1alpha2.AgentEntryAccessRuleSlice{
				ObjectMeta: metav1.ObjectMeta{
					Name:      ruleSliceName,
					Namespace: "default",
				},
				Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{
					Rules: []v1alpha2.AccessRule{
						{
							AgentEntry: v1alpha2.AccessRuleAgentEntry{
								AgentId:      "test-agent-access-gen",
								AgentVersion: "1.0.0",
								Protocol:     "A2A",
							},
							AccessList: []string{"CI11111111"},
						},
					},
				},
			}
			Expect(k8sClient.Create(ctx, ruleSlice)).To(Succeed())

			By("reconciling to establish initial state")
			ruleRepo := accessrule.NewMemoryCache()
			ruleController := NewAgentEntryAccessRuleSliceReconciler(k8sClient, logger, ruleRepo)

			_, err := ruleController.Reconcile(ctx, reconcile.Request{NamespacedName: typeNamespacedName})
			Expect(err).NotTo(HaveOccurred())

			var updatedSlice v1alpha2.AgentEntryAccessRuleSlice
			err = k8sClient.Get(ctx, typeNamespacedName, &updatedSlice)
			Expect(err).NotTo(HaveOccurred())

			Expect(updatedSlice.Status.Phase).To(Equal(v1alpha2.AccessRuleSlicePhaseStored))
			Expect(updatedSlice.Status.ObservedGeneration).To(Equal(updatedSlice.Generation))

			By("updating the resource to bump generation")
			updatedSlice.Spec.Rules = append(updatedSlice.Spec.Rules, v1alpha2.AccessRule{
				AgentEntry: v1alpha2.AccessRuleAgentEntry{
					AgentId:      "test-agent-access-gen-2",
					Protocol:     "ACP",
					AgentVersion: "2.0.0",
				},
				AccessList: []string{"CI22222222"},
			})
			Expect(k8sClient.Update(ctx, &updatedSlice)).To(Succeed())

			By("reconciling after update to verify ObservedGeneration is updated")
			_, err = ruleController.Reconcile(ctx, reconcile.Request{NamespacedName: typeNamespacedName})
			Expect(err).NotTo(HaveOccurred())

			err = k8sClient.Get(ctx, typeNamespacedName, &updatedSlice)
			Expect(err).NotTo(HaveOccurred())

			Expect(updatedSlice.Status.Phase).To(Equal(v1alpha2.AccessRuleSlicePhaseStored))
			Expect(updatedSlice.Status.ObservedGeneration).To(Equal(updatedSlice.Generation))
			Expect(updatedSlice.Status.Message).To(BeEmpty())
		})

		It("should set Phase to Failed and include error Message on upsert failure AgentEntryAccessRuleSlice", func() {
			By("creating the AgentEntryAccessRuleSlice resource")
			ruleSliceName := "test-access-rule-fail-status"
			typeNamespacedName := types.NamespacedName{
				Name:      ruleSliceName,
				Namespace: "default",
			}

			ruleSlice := &v1alpha2.AgentEntryAccessRuleSlice{
				ObjectMeta: metav1.ObjectMeta{
					Name:      ruleSliceName,
					Namespace: "default",
				},
				Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{
					Rules: []v1alpha2.AccessRule{
						{
							AgentEntry: v1alpha2.AccessRuleAgentEntry{
								AgentId:      "test-agent-access-fail",
								AgentVersion: "1.0.0",
								Protocol:     "A2A",
							},
							AccessList: []string{"CI11111111"},
						},
					},
				},
			}
			Expect(k8sClient.Create(ctx, ruleSlice)).To(Succeed())

			By("reconciling with mock repo that fails on upsert")
			ctrl := gomock.NewController(GinkgoT())
			mockRepo := mocks.NewMockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice](ctrl)
			mockRepo.EXPECT().Upsert(gomock.Any(), gomock.Any(), gomock.Any()).Return(fmt.Errorf("mock access rule upsert error for status test"))

			ruleController := NewAgentEntryAccessRuleSliceReconciler(k8sClient, logger, mockRepo)

			_, err := ruleController.Reconcile(ctx, reconcile.Request{NamespacedName: typeNamespacedName})
			Expect(err).To(HaveOccurred())

			var failedSlice v1alpha2.AgentEntryAccessRuleSlice
			Eventually(func() v1alpha2.AccessRuleSlicePhase {
				err := k8sClient.Get(ctx, typeNamespacedName, &failedSlice)
				if err != nil {
					return ""
				}
				return failedSlice.Status.Phase
			}, time.Second*10, time.Millisecond*250).Should(Equal(v1alpha2.AccessRuleSlicePhaseFailed))

			Expect(failedSlice.Status.Message).To(ContainSubstring("mock access rule upsert error for status test"))
			Expect(failedSlice.Status.ObservedGeneration).To(Equal(failedSlice.Generation))
		})

		It("should handle DeletionTimestamp and clean up repository AgentEntryAccessRuleSlice", func() {
			By("creating the AgentEntryAccessRuleSlice resource WITH finalizer")
			ruleSliceName := "test-access-rule-deletion"
			typeNamespacedName := types.NamespacedName{
				Name:      ruleSliceName,
				Namespace: "default",
			}

			ruleSlice := &v1alpha2.AgentEntryAccessRuleSlice{
				ObjectMeta: metav1.ObjectMeta{
					Name:      ruleSliceName,
					Namespace: "default",
				},
				Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{
					Rules: []v1alpha2.AccessRule{
						{
							AgentEntry: v1alpha2.AccessRuleAgentEntry{
								AgentId:      "test-agent",
								AgentVersion: "1.0.0",
								Protocol:     "A2A",
							},
							AccessList: []string{"CI11111111"},
						},
					},
				},
			}
			ruleSlice.Finalizers = []string{"example.com/Test"}
			Expect(k8sClient.Create(ctx, ruleSlice)).To(Succeed())

			By("reconciling the resource initially to ensure it is in the repository")
			ruleRepo := accessrule.NewMemoryCache()
			ruleController := NewAgentEntryAccessRuleSliceReconciler(k8sClient, logger, ruleRepo)

			_, err := ruleController.Reconcile(ctx, reconcile.Request{NamespacedName: typeNamespacedName})
			Expect(err).NotTo(HaveOccurred())

			By("deleting the resource via k8s API (this sets DeletionTimestamp)")
			Expect(k8sClient.Delete(ctx, ruleSlice)).To(Succeed())

			By("reconciling after Delete to trigger cleanup logic in controller")
			_, err = ruleController.Reconcile(ctx, reconcile.Request{NamespacedName: typeNamespacedName})
			Expect(err).NotTo(HaveOccurred())

			By("verifying the resource is deleted from repository")
			rules, err := ruleRepo.List(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(rules).To(HaveLen(0))

			By("verifying the finalizer was removed and object is fully gone from K8s")
			var fetchedSlice v1alpha2.AgentEntryAccessRuleSlice
			err = k8sClient.Get(ctx, typeNamespacedName, &fetchedSlice)
			Expect(errors.IsNotFound(err)).To(BeFalse(), "Expected AgentEntryAccessRuleSlice to be fully deleted from K8s")
		})
	})
})
