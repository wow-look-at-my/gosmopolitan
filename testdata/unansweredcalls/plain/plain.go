// A program of the standard library alone. Package os and package net issue
// calls that a macOS host does not answer, and they take another way there.
package main

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
)

func main() {
	out, err := exec.Command(os.Args[0]).Output()
	fmt.Println(len(out), err)
	fmt.Println(http.ListenAndServe("127.0.0.1:0", nil))
}
