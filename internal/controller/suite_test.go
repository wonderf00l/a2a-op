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
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	v1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
)

var (
	testEnv   *envtest.Environment
	cfg       *rest.Config
	k8sClient client.Client
	ctx       context.Context
	cancel    context.CancelFunc
)

func TestControllers(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Controllers Suite")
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
