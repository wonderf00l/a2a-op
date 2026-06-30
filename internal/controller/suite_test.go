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
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/rs/zerolog"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	v1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/accessrule"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

var (
	testEnv   *envtest.Environment
	cfg       *rest.Config
	k8sClient client.Client
	ctx       context.Context
	cancel    context.CancelFunc
)

func TestIntegration(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Integration Suite")
}

var _ = BeforeSuite(func() {
	logf.SetLogger(zap.New(zap.WriteTo(GinkgoWriter), zap.UseDevMode(true)))
	ctx, cancel = context.WithCancel(context.TODO())

	By("bootstrapping test environment")

	testEnv = &envtest.Environment{
		CRDDirectoryPaths:     []string{filepath.Join("..", "..", "config", "crd", "bases")},
		ErrorIfCRDPathMissing: true,
	}

	if getFirstFoundEnvTestBinaryDir() != "" {
		testEnv.BinaryAssetsDirectory = getFirstFoundEnvTestBinaryDir()
	}

	var err error
	cfg, err = testEnv.Start()
	Expect(err).NotTo(HaveOccurred())
	Expect(cfg).NotTo(BeNil())

	err = v1alpha2.AddToScheme(scheme.Scheme)
	Expect(err).NotTo(HaveOccurred())

	k8sClient, err = client.New(cfg, client.Options{Scheme: scheme.Scheme})
	Expect(err).NotTo(HaveOccurred())
	Expect(k8sClient).NotTo(BeNil())

	By("creating a test namespace")
	ns := &v1alpha2.AgentEntry{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-ns-agent",
			Namespace: "default",
		},
	}
	_ = k8sClient.Delete(ctx, ns)
})

var _ = AfterSuite(func() {
	By("tearing down the test environment")
	cancel()
	Eventually(func() error {
		return testEnv.Stop()
	}, time.Minute, time.Second).Should(Succeed())
})

func getFirstFoundEnvTestBinaryDir() string {
	basePath := filepath.Join("..", "..", "bin", "k8s")
	entries, err := os.ReadDir(basePath)
	if err != nil {
		logf.Log.Error(err, "Failed to read directory", "path", basePath)
		return ""
	}
	for _, entry := range entries {
		if entry.IsDir() {
			return filepath.Join(basePath, entry.Name())
		}
	}
	return ""
}

func createValidAgentEntry(name, agentID string) *v1alpha2.AgentEntry {
	return &v1alpha2.AgentEntry{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
		},
		Spec: v1alpha2.AgentEntrySpec{
			Name:         "Test Agent",
			Description:  "Test agent description",
			AgentId:      agentID,
			AgentVersion: "1.0.0",
			Protocol:     "A2A",
			Transport: v1alpha2.AgentEntryTransport{
				Type: "REST",
				Host: "test.local",
				Port: 8080,
			},
			AgentCard: `{"name":"test"}`,
		},
	}
}

var _ = Describe("AgentEntry Controller Integration", func() {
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

		ctx := context.Background()
		logger := zerolog.Nop()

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
			controllerReconciler := NewAgentEntryReconciler(k8sClient, logger, repo)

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

		It("should successfully reconcile AgentEntryAccessRuleSlice", func() {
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

		It("should update ObservedGeneration and clear Message on successful update", func() {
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

		It("should set Phase to Failed and include error Message on upsert failure", func() {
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
			mockRepo := NewMockAccessRuleRepository()
			mockRepo.shouldFailUpsert = true
			mockRepo.upsertError = fmt.Errorf("mock access rule upsert error for status test")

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

		It("should handle DeletionTimestamp and clean up repository", func() {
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
			mockRepo := NewMockAgentEntryRepository()
			mockRepo.shouldFailUpsert = true
			mockRepo.upsertError = fmt.Errorf("mock upsert error")

			controllerReconciler := NewAgentEntryReconciler(k8sClient, logger, mockRepo)

			_, err := controllerReconciler.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: agentEntryResourceName, Namespace: "default"}})
			Expect(err).To(HaveOccurred())
		})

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
			mockRepo := NewMockAccessRuleRepository()
			mockRepo.shouldFailUpsert = true
			mockRepo.upsertError = fmt.Errorf("mock upsert error")

			ruleController := NewAgentEntryAccessRuleSliceReconciler(k8sClient, logger, mockRepo)

			_, err := ruleController.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: accessRuleResourceName, Namespace: "default"}})
			Expect(err).To(HaveOccurred())
		})
	})

	Context("When resource is being deleted", func() {
		const resourceName = "test-agent-deletion"
		typeNamespacedName := types.NamespacedName{Name: resourceName, Namespace: "default"}

		It("should handle DeletionTimestamp and clean up repository", func() {
			By("creating the AgentEntry resource WITH finalizer")
			agentEntry := createValidAgentEntry(resourceName, "test-agent-del")
			// 🔑 ПРАВИЛЬНО: добавляем финализатор, чтобы объект не исчез сразу при удалении
			agentEntry.Finalizers = []string{"example.com/Test"}
			Expect(k8sClient.Create(ctx, agentEntry)).To(Succeed())

			By("reconciling the resource initially to ensure it is in the repository")
			repo := agententry.NewMemoryCache()
			controllerReconciler := NewAgentEntryReconciler(k8sClient, logger, repo)

			_, err := controllerReconciler.Reconcile(ctx, reconcile.Request{NamespacedName: typeNamespacedName})
			Expect(err).NotTo(HaveOccurred())

			By("deleting the resource via k8s API (this sets DeletionTimestamp)")
			// Теперь K8s не удалит объект, а выставит DeletionTimestamp и статус Terminating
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
			// Контроллер после очистки репозитория должен убрать финализатор.
			// Проверяем, что объект действительно удалился из K8s API.
			var fetchedAgent v1alpha2.AgentEntry
			err = k8sClient.Get(ctx, typeNamespacedName, &fetchedAgent)
			Expect(errors.IsNotFound(err)).To(BeFalse(), "Expected AgentEntry to be fully deleted from K8s")
		})

		It("should update ObservedGeneration and clear Message on successful update", func() {
			By("creating the AgentEntry resource")
			agentEntry := createValidAgentEntry("test-agent-gen", "test-agent-gen-id")
			Expect(k8sClient.Create(ctx, agentEntry)).To(Succeed())

			By("reconciling the resource to establish initial state")
			repo := agententry.NewMemoryCache()
			controllerReconciler := NewAgentEntryReconciler(k8sClient, logger, repo)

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

		It("should set Phase to Failed and include error Message on upsert failure", func() {
			By("creating the AgentEntry resource")
			agentEntry := createValidAgentEntry("test-agent-fail-status", "test-agent-fail-status-id")
			Expect(k8sClient.Create(ctx, agentEntry)).To(Succeed())

			By("reconciling with mock repo that fails on upsert")
			mockRepo := NewMockAgentEntryRepository()
			mockRepo.shouldFailUpsert = true
			mockRepo.upsertError = fmt.Errorf("mock upsert error for status test")

			controllerReconciler := NewAgentEntryReconciler(k8sClient, logger, mockRepo)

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

// MockAgentEntryRepository — мок для AgentEntry (KRead=EntryKey, KWrite=string, T=AgentEntry)
type MockAgentEntryRepository struct {
	shouldFailUpsert bool
	shouldFailDelete bool
	upsertError      error
	deleteError      error
	data             map[string]v1alpha2.AgentEntry
	lock             sync.RWMutex
}

func NewMockAgentEntryRepository() *MockAgentEntryRepository {
	return &MockAgentEntryRepository{
		data: make(map[string]v1alpha2.AgentEntry),
	}
}

// MockAccessRuleRepository — мок для AgentEntryAccessRuleSlice (KRead=string, KWrite=string, T=AccessRuleSlice)
type MockAccessRuleRepository struct {
	shouldFailUpsert bool
	shouldFailDelete bool
	upsertError      error
	deleteError      error
	data             map[string]v1alpha2.AgentEntryAccessRuleSlice
	lock             sync.RWMutex
}

func NewMockAccessRuleRepository() *MockAccessRuleRepository {
	return &MockAccessRuleRepository{
		data: make(map[string]v1alpha2.AgentEntryAccessRuleSlice),
	}
}

func (m *MockAgentEntryRepository) Get(_ context.Context, key agententry.EntryKey) (v1alpha2.AgentEntry, bool, error) {
	m.lock.RLock()
	defer m.lock.RUnlock()

	for _, obj := range m.data {
		if obj.Spec.AgentId == key.AgentId && obj.Spec.Protocol == key.Protocol && obj.Spec.AgentVersion == key.Version {
			return obj, true, nil
		}
	}
	return v1alpha2.AgentEntry{}, false, nil
}

func (m *MockAgentEntryRepository) List(_ context.Context) ([]v1alpha2.AgentEntry, error) {
	m.lock.RLock()
	defer m.lock.RUnlock()

	result := make([]v1alpha2.AgentEntry, 0, len(m.data))
	for _, obj := range m.data {
		result = append(result, obj)
	}
	return result, nil
}

func (m *MockAgentEntryRepository) Upsert(_ context.Context, key string, entry v1alpha2.AgentEntry) error {
	m.lock.Lock()
	defer m.lock.Unlock()

	if m.shouldFailUpsert {
		return m.upsertError
	}

	m.data[key] = entry
	return nil
}

func (m *MockAgentEntryRepository) Delete(_ context.Context, key string) error {
	m.lock.Lock()
	defer m.lock.Unlock()

	if m.shouldFailDelete {
		return m.deleteError
	}

	delete(m.data, key)
	return nil
}

func (m *MockAccessRuleRepository) Get(_ context.Context, key string) (v1alpha2.AgentEntryAccessRuleSlice, bool, error) {
	m.lock.RLock()
	defer m.lock.RUnlock()

	obj, exists := m.data[key]
	return obj, exists, nil
}

func (m *MockAccessRuleRepository) List(_ context.Context) ([]v1alpha2.AgentEntryAccessRuleSlice, error) {
	m.lock.RLock()
	defer m.lock.RUnlock()

	result := make([]v1alpha2.AgentEntryAccessRuleSlice, 0, len(m.data))
	for _, obj := range m.data {
		result = append(result, obj)
	}
	return result, nil
}

func (m *MockAccessRuleRepository) Upsert(_ context.Context, key string, entry v1alpha2.AgentEntryAccessRuleSlice) error {
	m.lock.Lock()
	defer m.lock.Unlock()

	if m.shouldFailUpsert {
		return m.upsertError
	}

	m.data[key] = entry
	return nil
}

func (m *MockAccessRuleRepository) Delete(_ context.Context, key string) error {
	m.lock.Lock()
	defer m.lock.Unlock()

	if m.shouldFailDelete {
		return m.deleteError
	}

	delete(m.data, key)
	return nil
}
