package main

import (
	"fmt"
	"io"
)

type customWriter struct {
	buffer []byte
}

func (w *customWriter) Write(p []byte) (n int, err error) {
	w.buffer = append(w.buffer, p...)
	return len(p), nil
}

func acceptsWriter(w io.Writer) {
	fmt.Fprint(w, "hello ")
	fmt.Fprint(w, "world")
}

func main() {
	w := &customWriter{}
	acceptsWriter(w)
	println(string(w.buffer))
}

// Output:
// hello world
