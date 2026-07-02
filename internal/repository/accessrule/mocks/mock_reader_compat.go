package mocks

import "go.uber.org/mock/gomock"

// MockReader preserves the reader-only mock API used by tests added before the
// repository mock was regenerated as the single accessrule mock type.
type MockReader[T any] = MockRepository[string, string, T]

func NewMockReader[T any](ctrl *gomock.Controller) *MockReader[T] {
	return NewMockRepository[string, string, T](ctrl)
}
