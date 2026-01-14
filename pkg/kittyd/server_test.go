package kittyd

import (
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
)

type MockTerminal struct {
	io.ReadWriteCloser
}

func (m *MockTerminal) Resize(rows, cols int) error {
	return nil
}

func TestSessionFactory(t *testing.T) {
	// Verify that we can define a factory that returns a Terminal
	factory := func() (Terminal, error) {
		return &MockTerminal{}, nil
	}
	
	term, err := factory()
	assert.NoError(t, err)
	assert.NotNil(t, term)
}

func TestSessionFactoryError(t *testing.T) {
	factory := func() (Terminal, error) {
		return nil, errors.New("fail")
	}
	
	term, err := factory()
	assert.Error(t, err)
	assert.Nil(t, term)
}
