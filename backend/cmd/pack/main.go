// Package a Linux Lambda bootstrap with executable Unix permissions even on Windows.
package main

import (
	"archive/zip"
	"io"
	"log"
	"os"
)

func check(e error) {
	if e != nil {
		log.Fatal(e)
	}
}
func main() {
	f, e := os.Open("../work/lambda/bootstrap")
	check(e)
	defer f.Close()
	output, e := os.Create("../work/lambda.zip")
	check(e)
	archive := zip.NewWriter(output)
	header := &zip.FileHeader{Name: "bootstrap", Method: zip.Deflate}
	header.SetMode(0755)
	w, e := archive.CreateHeader(header)
	check(e)
	_, e = io.Copy(w, f)
	check(e)
	check(archive.Close())
	check(output.Close())
}
