# Concepts

This page defines the files and resources ConfigUpdater works with. The application team writes an AppConfig with its values, and the platform team writes a `ConfigUpdater` resource that says where those values may go and what they may contain. CI attaches a flag schema to each image. The controller checks the values against the schema of the image the GitOps repository deploys, then writes them to that repository as a Kustomize Component. The diagram shows where each piece lives:

```mermaid
flowchart LR
    subgraph app["Application repository"]
        AC["app-config.yaml"]
        CODE["code"]
    end
    subgraph reg["OCI registry"]
        ART["app-config artifact<br/>dev-1043-e5f6a7b8"]
        IMG["image"]
        FS["flag schema<br/>(referrer)"]
    end
    subgraph cluster["Cluster"]
        CU["ConfigUpdater controller<br/>+ ConfigUpdater CRs"]
        GE["Argo CD / Flux"]
    end
    subgraph gitops["GitOps repository"]
        COMP["shard-*/app-config/<br/>Kustomize Component"]
    end

    AC -- CI --> ART
    CODE -- CI --> IMG
    IMG --- FS
    ART --> CU
    FS --> CU
    CU -- commit or MR --> COMP
    COMP --> GE

    classDef dev fill:#4263eb,stroke:#4263eb,color:#ffffff
    classDef store fill:#f59f00,stroke:#f59f00,color:#1a1a1a
    classDef ctrl fill:#0ca678,stroke:#0ca678,color:#ffffff
    linkStyle default stroke:#868e96,stroke-width:2px
    class AC,CODE dev
    class ART,IMG,FS,COMP store
    class CU,GE ctrl
```

## The AppConfig file

`app-config.yaml` sits at the root of the application repository and belongs to the application team. It's keyed by container name, and each container lists the flags, environment variables and secret names it needs:

```yaml
apiVersion: configupdater.ngdmquannn.github.io/v1alpha1
kind: AppConfig
workloads:
  api:
    flags:
      checkout-v2: "false"
    env:
      FEATURE_GIFT_CARDS: "false"
overrides:
  prod:
    api:
      flags:
        checkout-v2: "true"
```

In this example, `checkout-v2` is `"false"` in every environment except `prod`, where the override sets it to `"true"`.

The file isn't a Kubernetes resource, and nothing applies it to a cluster. Whenever it changes, CI pushes it to a registry as an Open Container Initiative (OCI) artifact tagged `<env>-<seq>-<sha>`, for example `dev-1043-e5f6a7b8`. The prefix names a publishing stream that you choose in CI, such as `dev` or `release`. It doesn't have to equal `spec.environment`: a `ConfigUpdater` with `environment: prod` can read `release-*` tags. `seq` is a number that CI increases on every push, and it decides the order: the controller always takes the matching tag with the highest `seq`.

The controller passes values through as written. It parses the file as YAML 1.2, so `on` stays the string `on`; if your application only treats `"on"` as enabled, write `"on"`, not `true`.

An AppConfig has two top-level fields:

| Field | Meaning |
|---|---|
| `workloads` | Defaults for every environment, keyed by container name. |
| `overrides` | Per-environment values merged on top of the defaults, keyed by environment and then container name. |

Each container entry, in either place, can set:

| Field | Meaning |
|---|---|
| `flags` | Values appended to the container arguments, or rendered as env entries, depending on the workload's `render` settings. |
| `env` | Extra environment variables. Add-only: an existing variable can't be overridden. |
| `passthrough` | Names of values already present in the pod, usually from a secret. Rendered as `NAME=$(NAME)` so the kubelet fills them in. |

## The ConfigUpdater resource

A `ConfigUpdater` is a custom resource (CR) that the platform team owns, stored in the controller's namespace (`configupdater-system` by default). Each one connects an artifact repository to a branch of a GitOps repository, and decides:

- which artifact tags to consider, and how to order them
- which environment block of the AppConfig to use
- which directories and workloads receive the configuration
- how flags are rendered for each workload, through `render.as` (`Args` or `Env`) and `argTemplate` (`["--{name}={value}"]` by default, or `["-{name}={value}"]`, `["--var", "{name}={value}"]` and so on)
- which names developers are allowed to set (`allowFlags`, `allowEnv`, `allowPassthrough`), all deny-by-default
- whether changes are committed directly or proposed as merge requests
- how strictly the flag schema is enforced (`schemaCheck: Enforce`, `Warn` or `Off`, per workload)

## The flag schema

The flag schema is a JSON document that CI attaches to each image as an OCI referrer. It lists the flags and environment variables the binary understands:

```json
{"flags": ["checkout-v2", "cart-ttl"], "env": ["FEATURE_GIFT_CARDS"]}
```

Each project decides how to produce the list. For a Go service, CI can parse the output of `-help`.

Before writing anything, the controller checks the configuration against the schema of the image the GitOps repository deploys, which it reads from the built manifests. The controller has no access to application namespaces, so it never asks the cluster what's running. If the configuration needs a newer image, the controller reports `Ready=False, reason=SchemaMismatch` and waits until the GitOps repository references that image. The image updater doesn't need to coordinate with ConfigUpdater: the next reconcile sees the new image, and the check passes.

A configuration reaches the cluster through one of these paths:

```mermaid
stateDiagram-v2
    direction LR
    [*] --> Waiting: config uses a flag the deployed image lacks
    Waiting --> Applied: image updater deploys an image that has it
    [*] --> Applied: every name is in the schema
    Applied --> [*]
```

## The generated Kustomize Component

For each target directory, the controller writes `<dir>/app-config/`, a Kustomize Component with a `kustomization.yaml` and one JSON 6902 patch per workload. The platform team enables it once per overlay with `components: [app-config]`. The controller regenerates everything inside that directory on every change and never writes outside it.

Each patch starts with a `test` operation that checks the container at the expected index has the expected name, then appends arguments or environment variables. If someone reorders the containers in the base, `kustomize build` fails instead of patching the wrong container.

## Guardrails set at install time

Guardrails are limits that no `ConfigUpdater` can override, set by whoever installs the controller. They exist because a `ConfigUpdater` points the controller's own Git credentials at a repository, which makes creating one a privileged action. The controller enforces these guardrails:

| Guardrail | Purpose |
|---|---|
| `allowedRegistries`, `allowedGitHosts` | A CR can't point the controller at an arbitrary host. |
| `protectedBranches` | Matching branches only ever receive merge requests. |
| `watchNamespace` | Only resources in this namespace are reconciled. Defaults to the controller namespace. |
| Secret annotations | A Git credential can only be used for the repositories and branches it names. |

## Write modes: direct commit or merge request

Each `ConfigUpdater` writes changes in one of two modes:

| Mode | When | Result |
|---|---|---|
| `Direct` | development and test branches | One commit per configuration change. |
| `PullRequest` | protected branches | One open merge request per `ConfigUpdater`, from the branch `configupdater/<name>`, force-pushed as new configurations arrive. The controller generates the description, which contains a per-workload diff. |

The first version opens GitLab merge requests; GitHub pull requests are planned for `v1beta1`.
