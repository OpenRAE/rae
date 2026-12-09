.PHONY: docs docs-local docs-links html

docs: docs-links

html: docs-local

docs-local:
	bash site/build.sh

docs-links: docs-local
	cd .. && go -C implementations/tooling/go run -mod=readonly ./cmd/policycheck --tool public-docs-links --repo-root ../../.. --output docs/_build/html
