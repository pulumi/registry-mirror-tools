# Registry mirror tools

Tools for publishing Pulumi provider packages to a registry mirror.

## Tools

Three commands that work together via pipes:

- `registry-mirror-discover` - discovers package versions and resolves schema URLs from the [pulumi/registry](https://github.com/pulumi/registry) git history (including unmerged PR branches)
- `registry-upstream-discover` - probes GitHub directly for schema files, useful for versions that were never added to the registry
- `registry-mirror-publish` - publishes packages to a registry API

These tools complement [resourcedocsgen](https://github.com/pulumi/registry/tree/main/tools/resourcedocsgen), which generates API documentation from provider schemas. See the [versioned docs example](#generate-versioned-docs) for how they work together.

Typical flow: `discover` outputs package specs with URLs, `publish` reads them from stdin and uploads to the API.

![Attended mode publishing](assets/publish-attended-mode.png)

## Examples

All examples assume [environment variables](#environment-variables) are set and you have a local clone of the registry:

```bash
git clone https://github.com/pulumi/registry.git --branch master
cd registry
```

For a smaller clone (~200MB vs ~1GB), use sparse checkout to fetch only the files discover needs:

```bash
git clone --sparse https://github.com/pulumi/registry.git --branch master
cd registry
git sparse-checkout set themes/default/data/registry/packages tools/resourcedocsgen/pkg/publishers
```

### Publish a specific version

Discover and publish a single package version:

```bash
echo "pulumi/pulumi/aws@6.50.0" | registry-mirror-discover ./registry | registry-mirror-publish
```

### Discover versions

Use `discover` to find versions from the registry repo's git history. Here we get the latest version of the `random` package (`--minor-count 1` means one version per major):

```bash
registry-mirror-discover ./registry --packages random --minor-count 1
```

Output is NDJSON (newline-delimited JSON) with schema URLs:
```json
{"source":"pulumi","publisher":"pulumi","name":"random","version":"4.16.0","schema_url":"https://...","docs_url":"https://..."}
```

Pipe to `publish`:

```bash
registry-mirror-discover ./registry --packages random --minor-count 1 | registry-mirror-publish
```

### Filter versions

Get the latest 3 major versions of multiple packages:

```bash
registry-mirror-discover ./registry \
  --packages aws,gcp,azure-native,kubernetes,random \
  --minor-count 1 \
  --major-count 3 | \
  registry-mirror-publish
```

Or filter by semver range:

```bash
registry-mirror-discover ./registry --packages aws --versions ">=6.0.0" | registry-mirror-publish
```

### Preview with dry-run

See what would be published without actually publishing:

```bash
registry-mirror-discover ./registry --packages aws --minor-count 1 --major-count 2 | \
  registry-mirror-publish --dry-run
```

### Interactive mode

Review and approve each version before publishing:

```bash
registry-mirror-discover ./registry --packages aws,random --major-count 1 | \
  registry-mirror-publish --attended
```

### Generate versioned docs

Use discover to get schema URLs for building versioned documentation:

```bash
registry-mirror-discover ./registry \
  --packages aws,gcp,azure-native,kubernetes \
  --minor-count 1 \
  --major-count 3 | while read pkg; do

  name=$(echo "$pkg" | jq -r .name)
  version=$(echo "$pkg" | jq -r .version)
  schema_url=$(echo "$pkg" | jq -r .schema_url)

  mkdir -p "versioned-docs/$name/$version"
  curl -sL "$schema_url" > "versioned-docs/$name/$version/schema.json"

  resourcedocsgen docs \
    --schemaFile "versioned-docs/$name/$version/schema.json" \
    --version "$version" \
    --docsOutDir "content/registry/packages/$name/$version/api-docs" \
    --packageTreeJSONOutDir "static/registry/packages/navs/$name/$version"
done
```

### CI: publish on registry update

Publish new versions when the pulumi/registry repo is updated. This workflow detects which packages changed and publishes their latest versions:

```yaml
name: Publish to mirror
on:
  push:
    branches: [main]
    paths: ['themes/default/data/registry/packages/*.yaml']

jobs:
  publish:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          repository: pulumi/registry
          fetch-depth: 0

      - name: Publish changed packages
        env:
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          PULUMI_ACCESS_TOKEN: ${{ secrets.PULUMI_ACCESS_TOKEN }}
          PULUMI_API_URL: https://api.your-instance.com
        run: |
          for file in $(git diff --name-only HEAD~1 'themes/default/data/registry/packages/*.yaml'); do
            registry-mirror-discover . --packages "$(basename "$file" .yaml)" --minor-count 1
          done | registry-mirror-publish
```

## Development

### With Nix

Enter the development shell with all required tools:

```bash
nix develop
```

Or with [direnv](https://direnv.net/), add `use flake` to `.envrc`.

Tools provided:

- [Go](https://go.dev/) (1.25+)
- [gopls](https://github.com/golang/tools/tree/master/gopls), [gotools](https://pkg.go.dev/golang.org/x/tools) (editor integration)
- [golangci-lint](https://golangci-lint.run/) (linting)
- [git](https://git-scm.com/) (required for git archaeology)
- [prek](https://github.com/j178/prek) (pre-commit hooks)

### Without Nix

Install the following:

- Go 1.25+
- golangci-lint
- git

Then install pre-commit hooks manually:

```bash
go install github.com/j178/prek@latest
prek install
```

## Setup

### Prerequisites

- Git CLI (2.x+)
- Clone of [pulumi/registry](https://github.com/pulumi/registry) with full history
- GitHub token (for fetching schemas)
- Pulumi access token (for publishing)

### Installation

```bash
# From source
make build

# Or go install
go install github.com/pulumi/registry-mirror-tools/cmd/registry-mirror-discover@latest
go install github.com/pulumi/registry-mirror-tools/cmd/registry-mirror-publish@latest
go install github.com/pulumi/registry-mirror-tools/cmd/registry-upstream-discover@latest
```

### Environment variables

```bash
export PULUMI_API_URL=https://api.example.com  # Required: API base URL (no trailing slash or /api)
export PULUMI_ACCESS_TOKEN=pul-...        # Required: for publishing
export GITHUB_TOKEN=ghp_...               # Recommended: for fetching schemas
export CONSOLE_ORG=my-org                 # Optional: org slug for console URLs
```

### Pulumi access token

Publishing to the registry requires a Pulumi access token with `RegistryAdmin` site access.

For self-hosted Pulumi Cloud instances, a site administrator must grant this access:

```bash
pulumi-admin users set-access <username> registry-admin
```

Then [create a personal access token](https://www.pulumi.com/docs/pulumi-cloud/access-management/access-tokens/) for that user.

The token is used by `registry-mirror-publish` to call the registry API endpoints:
- `POST /api/registry/packages/{source}/{publisher}/{name}/versions` - start publish
- `POST /api/registry/packages/{source}/{publisher}/{name}/versions/{version}/complete` - complete publish

### GitHub token

The GitHub token is used to fetch schemas and docs from `raw.githubusercontent.com`. It is optional but recommended.

Without a token, GitHub's rate limit is 60 requests per hour per IP address. With a token, the limit increases to 5,000 requests per hour. Each package requires multiple fetches (schema, docs), so without a token you should limit yourself to one-off fixes rather than bulk operations.

To create a token, go to [GitHub Settings > Developer settings > Personal access tokens](https://github.com/settings/tokens). No special scopes are required for reading public repositories.

## Reference

### registry-mirror-discover

```
registry-mirror-discover <registry-repo> [flags]
```

Discovers package versions from registry git history and resolves schema URLs.

| Flag | Description |
|------|-------------|
| `--packages` | Comma-separated package names (empty = all) |
| `--versions` | Semver range filter (`>=4.0.0`, `^5.0.0`, `6.x`) |
| `--minor-count N` | Keep N latest minors per major (latest patch each) |
| `--major-count N` | Limit to N most recent majors |
| `--format` | Output format: `ndjson` (default) or `json-array` |

Input modes:
- Package names via flags (discovers versions and resolves URLs)
- Package specs from stdin (resolves URLs only)

### registry-upstream-discover

```
registry-upstream-discover [flags]
```

Probes GitHub repositories directly to find schema files. Unlike `registry-mirror-discover` which uses registry git history, this tool probes GitHub directly. Useful for finding "orphaned" versions that were released but never added to the registry.

| Flag | Description |
|------|-------------|
| `--concurrency` | Parallel probes (default: 2) |
| `--format` | Output format: `ndjson` (default) or `json-array` |

Input: Package specs from stdin (source/publisher/name@version)

Schema URL patterns probed (in order):
1. `provider/cmd/pulumi-resource-{name}/schema.json`
2. `provider/cmd/pulumi-resource-{name}/schema.yaml`
3. `schema.json` (root)
4. `schema.yaml` (root)

Example:
```bash
echo "pulumi/pulumi/aws@6.52.0" | registry-upstream-discover | registry-mirror-publish ./registry
```

### registry-mirror-publish

Publishes packages to the registry API. Requires `PULUMI_API_URL` and `PULUMI_ACCESS_TOKEN` environment variables.

| Flag | Description |
|------|-------------|
| `--dry-run` | Show what would be published |
| `--attended` | Interactive confirmation prompt |
| `--concurrency` | Parallel workers (default: 4) |
| `--no-resolve-deps` | Fail when a base provider is not published, instead of publishing it first |
| `--max-retries` | Retries for transient errors (default: 3) |

Input: NDJSON from discover (must include `schema_url` and `docs_url`)

#### Base providers

A parameterized package, such as the OpenTofu providers, declares a `parameterization.baseProvider` in its schema. Before publishing the package, the tool checks that the base provider version is published. The base provider's source and publisher come from its entry in the registry repository, mapped to the API names the same way `registry-mirror-discover` does, so nothing is assumed about the instance. If the version is not published, the tool resolves its schema and docs from the registry repository history, or by probing GitHub, and publishes it first. Dependents that share a base provider wait for it, and it is published once. With `--no-resolve-deps` a missing base provider fails the package with `dependency_missing`.

Failure reasons: `dependency_missing`, `dependency_unresolvable`, `dependency_check_failed`, `dependency_failed` and `dependency_cycle`.

### Package spec format

```
source/publisher/name@version
```

Examples:
- `pulumi/pulumi/random@4.15.0`
- `pulumi/pulumiverse/acme@0.14.0`
