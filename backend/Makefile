# Used by `sam build` (BuildMethod: makefile). ARTIFACTS_DIR is provided by SAM.
build-ApiFunction:
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -tags lambda.norpc -trimpath -ldflags="-s -w" -o $(ARTIFACTS_DIR)/bootstrap ./cmd/api
