# Common tasks. Run "make help" to list them.

.PHONY: help ci test e2e image secrets up down logs status

help: ## List targets
	@grep -E '^[a-z0-9-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'

ci: ## Run all CI checks locally (format, vet, sqlc, build, tests)
	./scripts/ci.sh

test: ## All tests against a throwaway Podman Postgres (args: make test ARGS="-run TestAuthFlow -v")
	./scripts/test.sh $(ARGS)

e2e: ## Build the images and run the Playwright tests in a throwaway pod (args: make e2e ARGS="--grep drag")
	./scripts/e2e.sh $(ARGS)

image: ## Build the API and web container images
	# --format docker keeps the HEALTHCHECK (the default OCI format has no such field).
	podman build --format docker -t devtrack-api backend
	podman build -t devtrack-web frontend

secrets: ## Load deploy/secrets.yaml into Podman (create it from the example first)
	@test -f deploy/secrets.yaml || { echo "Create deploy/secrets.yaml from deploy/secrets.example.yaml first"; exit 1; }
	podman kube play --replace deploy/secrets.yaml

up: image ## Build the images and start the pod (app on http://localhost:8080)
	podman kube play --replace deploy/devtrack.yaml

down: ## Stop and remove the pod (keeps the database volume)
	podman kube down deploy/devtrack.yaml

logs: ## Follow the API logs
	podman logs -f devtrack-api

status: ## Show pod, containers and health
	podman pod ps --filter name=devtrack
	podman ps --pod --filter pod=devtrack --format "table {{.Names}}\t{{.Status}}"
