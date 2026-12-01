package toolkit

import (
	"os"
	"strings"
)

type (
	Registry struct {
		Host        string
		Image       string
		Secrets     string
		Parallelism int
	}
)

func (registry Registry) Login() error {
	arguments := []string{"login"}
	if registry.Host != "" {
		arguments = append(arguments, registry.Host)
	}

	login := Command("docker", append(arguments, "-u", os.Getenv(registry.Secrets+"_REGISTRY_USERNAME"), "--password-stdin")...)
	login.Stdout = os.Stderr
	login.Stdin = strings.NewReader(os.Getenv(registry.Secrets + "_REGISTRY_TOKEN"))

	return login.Run()
}
