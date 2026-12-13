# The problem

Most services have a few values that the application team owns: a feature toggle for a new checkout flow, a debug mode that must stay off in production, a timeout someone tuned during a load test. In a typical GitOps setup, the developers who know what these values do can't change them without a ticket to the platform team or a new image build. These setups lead to configuration that gets ahead of the code, secret references written by hand, and copies that drift between environments.

## Where application values end up

Application-owned values usually live in the platform team's deployment repository or in the image.

### In the platform team's deployment repository

The value is an argument or an environment variable in a manifest that the platform team owns, next to settings that belong to the infrastructure:

```yaml
containers:
  - name: api
    args:
      - --database-url=$(DATABASE_URL)   # platform team
      - --tls-cert=/etc/tls/tls.crt      # platform team
      - --checkout-v2=false              # application team, lives here anyway
```

The application team can't merge to that repository, so a one-line change turns into a request:

```mermaid
sequenceDiagram
    actor Dev as Developer
    actor Ops as Platform engineer
    participant Git as GitOps repository
    Dev->>Ops: ticket: "set --checkout-v2=true in staging"
    Note over Ops: waits in the queue
    Ops->>Git: edit manifest, open MR
    Ops->>Git: review, merge
    Git-->>Dev: deployed, hours or days later
    Dev->>Ops: ticket: "same for prod"
```

The platform engineer who approves it doesn't know what `checkout-v2` does, so the review checks the YAML and nothing else. The developer waits hours or days for a one-line change, and the platform engineer spends review time on a value they can't judge.

### Baked into the image

The other common answer is a config file copied into the image at build time. Nobody files a ticket, but changing `cart-ttl` from `30m` to `45m` now runs the whole pipeline: compile, build, push, scan, canary. The image tag changes for a release that contains no new code, and nothing in the tag tells you that only configuration changed.

## What goes wrong

These setups cause three problems.

### The configuration gets ahead of the code

A developer adds `--checkout-v2` to the manifest on Monday, but the image that defines the flag is still in review and ships on Wednesday. In between, every new pod runs the old binary with the new flag, and programs built on Go's standard `flag` package refuse to start:

```text
flag provided but not defined: -checkout-v2
Usage of /app/api:
  ...
```

The process exits with status 2, the new pods stay in `CrashLoopBackOff`, and the rollout stalls until someone reverts the manifest or the new image ships. Removing a flag breaks the same way in reverse: the code drops it, the manifest still sets it, and the next image crash-loops.

### Secret references are written by hand

Some servers read runtime variables only from repeated arguments such as `--var NAME=value`. Even a value that's already in a secret manager has to be listed in the manifest, one pair per variable:

```yaml
args:
  - --var
  - ARENA_PAYMENT_KEY=$(ARENA_PAYMENT_KEY)
  - --var
  - ARENA_SHARD_ID=$(ARENA_SHARD_ID)
  # ...and so on
```

Every new variable is another ticket, and a typo in a reference fails silently. If `ARENA_PAYMNET_KEY` doesn't exist in the container, Kubernetes doesn't expand the reference, and the application receives the literal string `$(ARENA_PAYMNET_KEY)`.

### Copies drift between environments

The same flag is set in dev, staging, production and one overlay per region. Someone copies each change by hand and eventually misses one, which shows up as a bug that only reproduces in one region.

## What a fix has to provide

A fix has to meet these requirements:

- Application developers change their own values without a ticket, and without an image build when only values change.
- The platform team still decides which values can be changed this way and where they're applied, and keeps a review step for protected environments.
- A configuration never reaches a pod whose binary doesn't understand it.
- Git remains the record of what runs where, so audit, diff and rollback keep working the way they do today.
- Secret values stay in the secret store and never pass through the new tooling.

ConfigUpdater is designed against that list. [Concepts](concepts.md) defines the resources and files involved, and the [proposal](proposals/0001-configupdater.md) has the full design.
