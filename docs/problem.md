# The problem

Most services carry a handful of values that are part of the application's
behaviour rather than its infrastructure: a feature toggle, a cheat mode that
must be off in production, a timeout tuned during a load test, the switch for
next week's event. This page describes what changing one of those values
costs in a typical GitOps setup, and why it goes wrong.

## Where these values end up

**In the deployment repository.** The value is an argument or an environment
variable in a manifest that the platform team owns:

```yaml
containers:
  - name: api
    args:
      - --database-url=$(DATABASE_URL)   # platform team
      - --tls-cert=/etc/tls/tls.crt      # platform team
      - --checkout-v2=false              # application team, lives here anyway
```

The application team cannot merge to that repository, so a one-line change
becomes a request:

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

The platform engineer reviewing it has no context on what `checkout-v2` does.
The review is a formality, but it still costs a queue.

**In the image.** The value sits in a config file copied into the image at
build time. Nobody files a ticket, but every change is a full pipeline run:
compile, build, push, scan, canary. A one-character change goes through the
same process as a release.

## What goes wrong

**The configuration gets ahead of the code.** A developer adds `--checkout-v2`
to the manifest before the image that defines the flag is deployed. Programs
built on Go's standard `flag` package refuse to start:

```
flag provided but not defined: -checkout-v2
Usage of /app/api:
  ...
```

The pod crash-loops until someone reverts the manifest or the new image
arrives. The same happens in reverse when code removes a flag that the
manifest still sets.

**Secrets get listed by hand.** Some servers read runtime variables only from
repeated arguments, for example `--var NAME=value`. A value stored in a secret
manager still has to be wired through the manifest:

```yaml
args:
  - --var
  - ARENA_PAYMENT_KEY=$(ARENA_PAYMENT_KEY)
  - --var
  - ARENA_SHARD_ID=$(ARENA_SHARD_ID)
  # ...one pair per variable
```

Each new variable is another ticket, and a typo silently passes the literal
string `$(ARENA_PAYMENT_KEY)` to the application.

**Environments drift.** The same flag is set in five places (dev, staging,
production, one overlay per region). Every change is copied by hand, and
sooner or later one copy is missed.

## What a fix needs to provide

- Application developers change their own values, without a ticket and
  without an image build.
- The platform team still decides *which* values can be changed this way and
  *where* they are applied, and keeps a review step for protected
  environments.
- A configuration never reaches a pod whose binary does not understand it.
- Git remains the record of what runs where, so audit, diff and rollback keep
  working.
- Secrets stay where they are.

configupdater is an attempt at exactly that list. See [Concepts](concepts.md)
for how it works and the [proposal](proposals/0001-configupdater.md) for the
full design.
