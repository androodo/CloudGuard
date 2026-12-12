package main

import (
	"cloudguard/internal/demo"
	"fmt"
)

func main() { fmt.Println(string(demo.Event(demo.Resources(demo.Main)[0], 1))) }
