APP=http-service

.PHONY: run test cover mock tidy

run:
	go run ./cmd/http-service

test:
	go test ./...

cover:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

mock:
	mockgen -source=internal/service/project.go -destination=internal/service/mock_project_test.go -package=service

tidy:
	go mod tidy
