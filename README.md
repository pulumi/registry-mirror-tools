# Registry mirror tools

Tools for publishing Pulumi provider packages to a registry mirror.

## Tools

Three commands that work together via pipes:

- `registry-mirror-discover` - discovers package versions and resolves schema URLs from the [pulumi/registry](https://github.com/pulumi/registry) git history (the history of the checked-out commit only)
- `registry-upstream-discover` - probes GitHub directly for schema files, useful for versions that were never added to the registry
- `registry-mirror-publish` - publishes packages to a registry API

These tools complement [resourcedocsgen](https://github.com/pulumi/registry/tree/master/tools/resourcedocsgen), which generates API documentation from provider schemas. See the [versioned docs example](#generate-versioned-docs) for how they work together.

Typical flow: `discover` outputs package specs with URLs, `publish` reads them from stdin and uploads to the API.

## Mirror the public registry

The main use is to copy the public registry's packages into another registry, such as a self-hosted instance. Before the first run:

1. Create the `pulumi` and `opentofu` sources on the target instance. The tools never create them, and a publish to a missing source fails with a 404. See [Registry sources](#registry-sources).
2. Set [`PULUMI_API_URL`, `PULUMI_ACCESS_TOKEN` and `GITHUB_TOKEN`](#environment-variables). The token needs `RegistryAdmin` site access.
3. Clone the registry with its full history, because discover reads versions from it:

```bash
git clone https://github.com/pulumi/registry.git --branch master
```

For a smaller clone (about 200MB instead of 1GB), use a sparse checkout. It keeps the history and fetches only the files discover needs:

```bash
git clone --sparse https://github.com/pulumi/registry.git --branch master
cd registry
git sparse-checkout set themes/default/data/registry/packages tools/resourcedocsgen/pkg/publishers
cd ..
```

Check what would be published, then publish the last three majors of every package, with the latest minor of each:

```bash
registry-mirror-discover ./registry --minor-count 1 --major-count 3 | registry-mirror-publish ./registry --dry-run
registry-mirror-discover ./registry --minor-count 1 --major-count 3 | registry-mirror-publish ./registry
```

Things to know:

- **Missing sources fail every package.** If `pulumi` or `opentofu` does not exist, each publish fails at the start step with `start publish failed: 404`.
- **Runs can be repeated.** Versions that are already published are skipped, so an interrupted or partly failed run continues where it stopped. The exit status is not zero when any package failed.
- **OpenTofu packages need a base provider.** Their schemas name a base provider, such as `terraform-provider`. It is published first when it is missing, and once for all the packages that share it. With `--no-resolve-deps` a missing base provider fails the package instead.
- **Schema versions must match.** The service rejects a schema whose own `version` differs from the version being published. The tool rewrites a differing `version` in the uploaded schema, such as `0.0.0-dev`, `0.0.0` or `0.0.8+dirty`, to the published version, and leaves a schema without a `version` alone.
- **Set `GITHUB_TOKEN`.** Without it GitHub allows 60 requests per hour, and each package needs several.
- **There is no default API URL.** `PULUMI_API_URL` must be set, so that a run cannot reach a production instance by accident. It must use https, unless it points at `localhost`.
- **Review first with `--dry-run` or `--attended`.** `--dry-run` only reads from the API. `--attended` asks before each version.

Versions that were never added to the registry repository can be found with `registry-upstream-discover`.

## Examples

All examples assume [credentials are set](#environment-variables) and that `./registry` is a clone of the registry, as above.

### Publish a specific version

Discover and publish a single package version:

```bash
echo "pulumi/pulumi/aws@6.50.0" | registry-mirror-discover ./registry | registry-mirror-publish ./registry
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
registry-mirror-discover ./registry --packages random --minor-count 1 | registry-mirror-publish ./registry
```

### Filter versions

Get the latest 3 major versions of multiple packages:

```bash
registry-mirror-discover ./registry \
  --packages aws,gcp,azure-native,kubernetes,random \
  --minor-count 1 \
  --major-count 3 | \
  registry-mirror-publish ./registry
```

Or filter by semver range:

```bash
registry-mirror-discover ./registry --packages aws --versions ">=6.0.0" | registry-mirror-publish ./registry
```

### Preview with dry-run

See what would be published without actually publishing:

```bash
registry-mirror-discover ./registry --packages aws --minor-count 1 --major-count 2 | \
  registry-mirror-publish ./registry --dry-run
```

### Interactive mode

Review and approve each version before publishing:

```bash
registry-mirror-discover ./registry --packages aws,random --major-count 1 | \
  registry-mirror-publish ./registry --attended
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

### CI: keep a mirror up to date

Publishing is idempotent: versions that are already published are skipped. A scheduled job can therefore run the whole mirror command, with no need to work out which packages changed:

```yaml
name: Mirror the registry
on:
  schedule:
    - cron: '0 3 * * *'
  workflow_dispatch:

concurrency:
  group: registry-mirror
  cancel-in-progress: false

permissions:
  contents: read

jobs:
  mirror:
    runs-on: ubuntu-latest
    timeout-minutes: 120
    steps:
      - uses: actions/checkout@v4
        with:
          repository: pulumi/registry
          fetch-depth: 0
          persist-credentials: false

      - uses: actions/setup-go@v5
        with:
          go-version: stable

      - name: Install the mirror tools
        run: |
          go install github.com/pulumi/registry-mirror-tools/cmd/registry-mirror-discover@<commit>
          go install github.com/pulumi/registry-mirror-tools/cmd/registry-mirror-publish@<commit>
          echo "$(go env GOPATH)/bin" >> "$GITHUB_PATH"

      - name: Publish
        env:
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          PULUMI_API_URL: ${{ vars.MIRROR_API_URL }}
          PULUMI_ACCESS_TOKEN: ${{ secrets.MIRROR_ACCESS_TOKEN }}
        shell: bash
        run: |
          set -o pipefail
          registry-mirror-discover . --minor-count 1 --major-count 3 | registry-mirror-publish .
```

The job fails when any package fails to publish, so a failed run is visible and the next scheduled run tries the same versions again. Pin the tools to a commit so that a change to them does not alter the mirror unnoticed. The `pulumi` and `opentofu` sources must exist on the target instance before the first run.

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
- The `pulumi` and `opentofu` [registry sources](#registry-sources) on the target instance

### Installation

For a scheduled or unattended run, install a specific commit instead of `@latest`, as in the [CI example](#ci-keep-a-mirror-up-to-date), so that a change to the tools doesn't change the mirror unnoticed.

```bash
# From source
make build

# Or go install
go install github.com/pulumi/registry-mirror-tools/cmd/registry-mirror-discover@latest
go install github.com/pulumi/registry-mirror-tools/cmd/registry-mirror-publish@latest
go install github.com/pulumi/registry-mirror-tools/cmd/registry-upstream-discover@latest
```

### Environment variables

| Variable | Description |
|----------|-------------|
| `PULUMI_API_URL` | Required. API base URL without `/api`, using https unless it is `localhost`. |
| `PULUMI_ACCESS_TOKEN` | Required for publishing. |
| `GITHUB_TOKEN` | Recommended, for fetching schemas. |
| `CONSOLE_ORG` | Optional. Org slug for console URLs. |

Pass the tokens to the one process that needs them, and keep them out of shell profiles and command lines. Either read the secret for a single command:

```bash
PULUMI_ACCESS_TOKEN=$(<command that prints the token>) registry-mirror-publish ./registry
```

or run the command through a tool that puts secrets in its environment, for example a Pulumi ESC environment:

```bash
pulumi env run <org>/<environment> -- registry-mirror-publish ./registry
```

`registry-mirror-discover` needs no credentials, so run it outside either form and pipe its output in.

### Pulumi access token

Publishing to the registry requires a Pulumi access token with `RegistryAdmin` site access.

For self-hosted Pulumi Cloud instances, a site administrator must grant this access:

```bash
pulumi-admin users set-access <username> registry-admin
```

Then [create a personal access token](https://www.pulumi.com/docs/pulumi-cloud/access-management/access-tokens/) for that user.

The token is used by `registry-mirror-publish` to call the registry API endpoints:
- `GET /api/registry/packages/{source}/{publisher}/{name}/versions` and `.../versions/{version}` - check what is already published
- `POST /api/registry/packages/{source}/{publisher}/{name}/versions` - start publish
- `POST /api/registry/packages/{source}/{publisher}/{name}/versions/{version}/complete` - complete publish

### Registry sources

The tools publish to the `pulumi` and `opentofu` sources, and they never create a source. Neither does the service on publish: a publish to a source that does not exist fails at the start step with a 404, and the failure reason reads `start publish failed: 404`. Publishers are created on first publish.

On a self-hosted instance, a site administrator creates the public sources once before the first publish:

```bash
pulumi-admin registry source create pulumi public
pulumi-admin registry source create opentofu public
```

Publishing to a public source needs `RegistryAdmin` site access. The `private` source is created by a migration and is not used by these tools.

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
| `--max-dependency-depth` | Maximum depth of base providers to publish first (default: 5) |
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
