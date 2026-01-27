package kittyd

import (
	"io"
)

// EchoTerminal implements Terminal interface.
// It directly copies input to output (loopback), useful for testing and demos.
type EchoTerminal struct {
	reader *io.PipeReader
	writer *io.PipeWriter
}

// NewEchoTerminal creates a new EchoTerminal session.
func NewEchoTerminal() *EchoTerminal {
	r, w := io.Pipe()
	return &EchoTerminal{
		reader: r,
		writer: w,
	}
}

// Read from the loopback pipe.
func (t *EchoTerminal) Read(p []byte) (int, error) {
	return t.reader.Read(p)
}

// Write to the loopback pipe (echoing back to Read).
func (t *EchoTerminal) Write(p []byte) (int, error) {
	return t.writer.Write(p)
}

// Close the loopback pipe.
func (t *EchoTerminal) Close() error {
	return t.writer.Close()
}

// Resize is a no-op for EchoTerminal.
func (t *EchoTerminal) Resize(rows, cols int) error {
	return nil
}
