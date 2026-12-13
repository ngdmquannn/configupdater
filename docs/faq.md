# Frequently asked questions

ConfigUpdater restarts pods on every change, never handles secret values, and works with OCI 1.1 registries, Kustomize and GitLab today. The [proposal](proposals/0001-configupdater.md) has the full design behind each answer.

## Why not put the flags in a ConfigMap and let the application read it?

That works if the application reads a file, or you're willing to change it so it does. ConfigUpdater is for values the application already takes as arguments or environment variables, where the change should be reviewed and recorded in Git like any other deployment change. If you edit a ConfigMap in the cluster, the GitOps engine's self-heal also reverts it.

## Why not let CI commit to the GitOps repository directly?

Then every application pipeline needs write access to the deployment repository, and the rules about what may change get copied into every pipeline file. With ConfigUpdater, the controller holds one credential per repository and runs the same validation on every change.

## Does a flag change restart my pods?

Yes. The change modifies the pod template, so it rolls out like any other template change. If a value has to change without a restart, have the application watch a file or a remote source instead.

## What happens if I push a flag before the image that defines it?

The controller writes nothing. The `ConfigUpdater` reports `Ready=False` with reason `SchemaMismatch` and an Event that names the workload and the flag. Once the new image is deployed, the next reconcile applies the configuration.

Removing a flag is the reverse case: take it out of `app-config.yaml` first and out of the code afterwards. `configupdater lint` in CI fails the build if the new binary no longer declares something the configuration still sets.

## Can a developer read a secret through ConfigUpdater?

Not one they couldn't read before. The controller rejects any value containing `$(`, so an AppConfig can't reference arbitrary environment variables. The only way to emit `$(NAME)` is `passthrough`, and only for names the platform team listed in `allowPassthrough`, which is empty by default.

## Can a developer change infrastructure settings?

A developer can set only names that match the `ConfigUpdater` allow lists, and can't override arguments or variables already in the base manifest. The controller always rejects environment variable names that change how a runtime loads code or reaches the network, such as `LD_PRELOAD`, `JAVA_TOOL_OPTIONS` or `HTTPS_PROXY`.

The merge request is a review aid, not a security boundary: a developer can still change a flag's default in code and ship it as an image update.

## How do I roll back?

Revert the change in the application repository. CI publishes a new artifact with a higher sequence number, and the controller applies it. During an incident, set `spec.suspend: true` first so the controller stops writing, then revert the GitOps repository by hand.

## Does it replace argocd-image-updater?

No. ConfigUpdater never changes images; it reads the image the GitOps repository deploys only to check the configuration against it. Keep using whatever updates your images today.

## Which registries work?

Any registry that implements the OCI 1.1 referrers API, for example Harbor 2.8 or later. When you promote images between registries, use `oras cp -r` so the flag schema is copied too; `skopeo copy` drops referrers.

## Does it work with GitHub?

Not in the first version. `v1alpha1` opens GitLab merge requests; GitHub pull requests are planned for `v1beta1`. Direct commits work with any Git host the guardrails allow.

## Does it work with Helm?

Not yet. `v1alpha1` writes Kustomize Components. Writing to Helm values files is planned for `v1beta1`.

## Does it support Docker Compose?

No. ConfigUpdater relies on a GitOps engine to apply what it commits, and a Docker Compose deployment has no equivalent.
