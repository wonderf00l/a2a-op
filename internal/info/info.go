package info

import "fmt"

var (
	Version  string
	Branch   string
	CommitID string
)

func Init() {
	fmt.Printf("Версия - %s, коммит - %s, ветка сборки - %s \n", Version, CommitID, Branch)
}
