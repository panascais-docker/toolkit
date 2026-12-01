package toolkit

import (
	"context"
	"os"
	"strings"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/crane"
	"github.com/google/go-containerregistry/pkg/name"
)

type (
	Registry struct {
		Host        string
		Image       string
		Secrets     string
		Parallelism int
	}

	keychain []Registry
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

func (registries keychain) Resolve(resource authn.Resource) (authn.Authenticator, error) {
	for _, registry := range registries {
		host := registry.Host
		if host == "" {
			host = name.DefaultRegistry
		}

		username := os.Getenv(registry.Secrets + "_REGISTRY_USERNAME")
		if username != "" && resource.RegistryStr() == host {
			return &authn.Basic{Username: username, Password: os.Getenv(registry.Secrets + "_REGISTRY_TOKEN")}, nil
		}
	}

	return authn.Anonymous, nil
}

func craneOptions(ctx context.Context, registries ...Registry) []crane.Option {
	return []crane.Option{crane.WithContext(ctx), crane.WithAuthFromKeychain(authn.NewMultiKeychain(keychain(registries), authn.DefaultKeychain))}
}
