package main

import "embed"

//go:embed s3.example.yaml files.example.txt
var embeddedExamples embed.FS
