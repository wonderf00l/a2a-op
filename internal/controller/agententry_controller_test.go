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

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/rs/zerolog"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	aisynapsesberv1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry"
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
})
