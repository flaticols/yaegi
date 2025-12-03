package main

import (
	"fmt"
	"io"
)

type bufferWriterCloser struct {
	buffer []byte
	closed bool
}

func (w *bufferWriterCloser) Write(p []byte) (n int, err error) {
	if w.closed {
		return 0, fmt.Errorf("writer is closed")
	}
	w.buffer = append(w.buffer, p...)
	return len(p), nil
}

func (w *bufferWriterCloser) Close() error {
	w.closed = true
	return nil
}

func useWriter(w io.Writer) {
	fmt.Fprint(w, "test")
}

func useCloser(c io.Closer) {
	c.Close()
}

func main() {
	w := &bufferWriterCloser{}
	useWriter(w)
	useCloser(w)
	println(string(w.buffer))
	println(w.closed)
}

// Output:
// test
// true
