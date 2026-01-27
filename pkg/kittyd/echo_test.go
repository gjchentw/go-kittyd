package kittyd

import (
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEchoTerminal_ReadWrite(t *testing.T) {
	term := NewEchoTerminal()
	defer term.Close()

	data := []byte("hello world")

	// Use a goroutine for Read because io.Pipe Write blocks until Read is called.
	done := make(chan bool)
	buf := make([]byte, len(data))
	go func() {
		n, err := term.Read(buf)
		assert.NoError(t, err)
		assert.Equal(t, len(data), n)
		done <- true
	}()

	// Test Write
	n, err := term.Write(data)
	assert.NoError(t, err)
	assert.Equal(t, len(data), n)

	<-done
	assert.Equal(t, data, buf)
}

func TestEchoTerminal_Close(t *testing.T) {
	term := NewEchoTerminal()

	// Close the terminal
	err := term.Close()
	assert.NoError(t, err)

	// Reading should return EOF
	buf := make([]byte, 1024)
	_, err = term.Read(buf)
	assert.ErrorIs(t, err, io.EOF)

	// Writing should return error (pipe closed)
	_, err = term.Write([]byte("data"))
	assert.Error(t, err)
}

func TestEchoTerminal_Resize(t *testing.T) {
	term := NewEchoTerminal()
	defer term.Close()

	// Resize should be a no-op and return nil
	err := term.Resize(24, 80)
	assert.NoError(t, err)
}
