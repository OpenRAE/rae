.PHONY: docs docs-local docs-links html

docs: docs-links

html: docs-local

docs-local:
	bash site/build.sh

docs-links:
	bash site/build.sh --check-links
