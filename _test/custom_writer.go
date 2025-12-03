package main

import "fmt"

type writer struct {
	written []byte
}

func (w *writer) Write(p []byte) (n int, err error) {
	w.written = p
	return len(p), nil
}

func main() {
	w := new(writer)
	fmt.Fprint(w, "gi")
	print(string(w.written))
}

// Output:
// gi
