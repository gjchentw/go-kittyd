package kittyd

import (
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEchoTerminal_ReadWrite(t *testing.T) {
	t.Parallel()

	term := NewEchoTerminal()
	defer func() {
		assert.NoError(t, term.Close())
	}()

	data := []byte("hello world")

	type readResult struct {
		n   int
		err error
	}

	// Use a goroutine for Read because io.Pipe Write blocks until Read is called.
	done := make(chan readResult, 1)
	buf := make([]byte, len(data))
	go func() {
		n, err := term.Read(buf)
		done <- readResult{n: n, err: err}
	}()

	// Test Write
	n, err := term.Write(data)
	require.NoError(t, err)
	assert.Equal(t, len(data), n)

	res := <-done
	require.NoError(t, res.err)
	assert.Equal(t, len(data), res.n)
	assert.Equal(t, data, buf)
}

func TestEchoTerminal_Close(t *testing.T) {
	t.Parallel()

	term := NewEchoTerminal()

	// Close the terminal
	err := term.Close()
	require.NoError(t, err)

	// Reading should return EOF
	buf := make([]byte, 1024)
	_, err = term.Read(buf)
	require.ErrorIs(t, err, io.EOF)

	// Writing should return error (pipe closed)
	_, err = term.Write([]byte("data"))
	require.Error(t, err)
}

func TestEchoTerminal_Resize(t *testing.T) {
	t.Parallel()

	term := NewEchoTerminal()
	defer func() {
		assert.NoError(t, term.Close())
	}()

	// Resize should be a no-op and return nil
	err := term.Resize(24, 80)
	require.NoError(t, err)
}
