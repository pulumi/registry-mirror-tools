# Registry Mirror Tools

Tools for publishing Pulumi provider packages.

![Attended mode publishing](assets/publish-attended-mode.png)

## Examples

### CI: publish on registry update

Publish new versions when the pulumi/registry repo is updated:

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
          REGISTRY_REPO: ${{ github.workspace }}
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          PULUMI_ACCESS_TOKEN: ${{ secrets.PULUMI_ACCESS_TOKEN }}
          PULUMI_API_URL: https://api.your-instance.com
        run: |
          CHANGED=$(git diff --name-only HEAD~1 -- 'themes/default/data/registry/packages/*.yaml' | \
            sed 's|.*/||; s|\.yaml$||' | paste -sd,)
          registry-mirror-scope --packages "$CHANGED" --minor-count 1 | \
            registry-mirror-publish
```

### Backfill a mirror

Populate a new mirror with recent versions of key packages:

```bash
export REGISTRY_REPO=/path/to/registry
export GITHUB_TOKEN=ghp_xxx
export PULUMI_ACCESS_TOKEN=pul-xxx
export PULUMI_API_URL=https://api.your-instance.com

registry-mirror-scope \
  --packages aws,gcp,azure-native,kubernetes,random \
  --minor-count 1 \
  --major-count 3 | \
  registry-mirror-publish
```

### Publish specific versions

```bash
export REGISTRY_REPO=/path/to/registry
export GITHUB_TOKEN=ghp_xxx
export PULUMI_ACCESS_TOKEN=pul-xxx
export PULUMI_API_URL=https://api.your-instance.com

echo "pulumi/pulumi/aws@6.50.0" | registry-mirror-publish
```

```bash
export REGISTRY_REPO=/path/to/registry
export GITHUB_TOKEN=ghp_xxx
export PULUMI_ACCESS_TOKEN=pul-xxx
export PULUMI_API_URL=https://api.your-instance.com

cat <<EOF | registry-mirror-publish
pulumi/pulumi/aws@6.50.0
pulumi/pulumi/aws@6.49.0
pulumi/pulumi/random@4.15.0
EOF
```

### Preview before publishing

```bash
export REGISTRY_REPO=/path/to/registry

registry-mirror-scope --packages aws --minor-count 1 --major-count 2 | \
  registry-mirror-publish --dry-run
```

### Interactive mode

```bash
export REGISTRY_REPO=/path/to/registry
export GITHUB_TOKEN=ghp_xxx
export PULUMI_ACCESS_TOKEN=pul-xxx

registry-mirror-scope --packages aws,random --major-count 1 | \
  registry-mirror-publish --attended
```

### Inspect artifacts

```bash
export REGISTRY_REPO=/path/to/registry
export GITHUB_TOKEN=ghp_xxx

registry-mirror-scope --packages random --versions ">=4.15.0" | \
  registry-mirror-dig --output /tmp/artifacts

ls /tmp/artifacts/random/4.15.0/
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
go install github.com/pulumi/registry-mirror-tools/cmd/registry-mirror-scope@latest
go install github.com/pulumi/registry-mirror-tools/cmd/registry-mirror-publish@latest
go install github.com/pulumi/registry-mirror-tools/cmd/registry-mirror-dig@latest
```

### Environment variables

```bash
export REGISTRY_REPO=/path/to/registry    # Required: local registry clone
export GITHUB_TOKEN=ghp_...               # Required: for fetching schemas
export PULUMI_ACCESS_TOKEN=pul-...        # Required: for publishing
export PULUMI_API_URL=https://api...      # Optional: defaults to api.pulumi.com
export CONSOLE_ORG=my-org                 # Optional: org slug for console URLs in output
```

## Reference

### registry-mirror-scope

Enumerates package versions from registry git history.

| Flag | Description |
|------|-------------|
| `--packages` | Comma-separated package names (empty = all) |
| `--versions` | Semver range filter (`>=4.0.0`, `^5.0.0`, `6.x`) |
| `--minor-count N` | Keep N latest minors per major (latest patch each) |
| `--major-count N` | Limit to N most recent majors |
| `--format` | Output format: `lines` (default) or `json` |

### registry-mirror-publish

Publishes packages to the registry API (performs dig internally).

| Flag | Description |
|------|-------------|
| `--api-url` | Registry API URL (default: api.pulumi.com) |
| `--dry-run` | Show what would be published |
| `--attended` | Interactive confirmation prompt |
| `--concurrency` | Parallel workers (default: 4) |
| `--no-resolve-deps` | Fail instead of auto-resolving dependencies |
| `--max-retries` | Retries for transient errors (default: 3) |

### registry-mirror-dig

Extracts artifacts via git archaeology (use when you need to inspect before publishing).

| Flag | Description |
|------|-------------|
| `--output` | Output directory for artifacts |
| `--skip-existing` | Skip packages already in output |
| `--attended` | Interactive confirmation prompt |

### Package spec format

```
source/publisher/name@version
```

Examples:
- `pulumi/pulumi/random@4.15.0`
- `pulumi/pulumiverse/acme@0.14.0`
