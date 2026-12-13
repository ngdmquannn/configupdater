# FAQ

### Why not put the flags in a ConfigMap and let the application read it?

That works when the application reads a file and you are willing to change
it to do so. configupdater targets the cases where values are arguments or
environment variables the application already understands, and where the
change has to be reviewed and recorded in Git like any other deployment
change. A ConfigMap edited in the cluster also fights the GitOps engine's
self-heal.

### Why not let CI commit to the GitOps repository directly?

Every application pipeline would need write access to the deployment
repository, and the rules about what may be changed would live in dozens of
pipeline files. configupdater keeps one credential per repository, in one
place, and applies the same validation to every change.

### Does a flag change restart my pods?

Yes. The change ends up in the pod template, so it rolls out like any other
template change. If you need values to change without a restart, have the
application watch a file or a remote source instead.

### Can a developer read a secret through configupdater?

Not one they could not read before. Values containing `$(` are rejected, so
an AppConfig cannot reference arbitrary environment variables. The only way to
emit `$(NAME)` is `passthrough`, and only for names the platform team listed in
`allowPassthrough`.

### Can a developer change infrastructure settings?

Only names that match the `ConfigUpdater` allow lists can be set at all, and
existing arguments or variables in the base manifest cannot be overridden.
Names that change how a runtime loads code or makes network calls, such as
`LD_PRELOAD`, `JAVA_TOOL_OPTIONS` or `HTTPS_PROXY`, are always rejected.

### What happens if I push a flag before the image that defines it?

Nothing is written. The `ConfigUpdater` reports `Ready=False` with reason
`SchemaMismatch` and names the flag. Once the new image is deployed, the next
reconcile applies the configuration.

### How do I roll back?

Revert the change in the application repository. CI publishes a new artifact
and the controller applies it. During an incident, set `spec.suspend: true`
first, then revert the GitOps repository by hand.

### Does it replace argocd-image-updater?

No. configupdater never changes images. It reads the image that is currently
deployed and checks the configuration against it. Keep using whatever updates
your images today.

### Which registries work?

Any registry that implements the OCI 1.1 referrers API, for example Harbor 2.8
or later. Promote images with `oras cp -r` so the flag schema is copied along;
`skopeo copy` drops referrers.

### Does it work with Helm?

Not yet. `v1alpha1` writes Kustomize Components. Writing to Helm values files
is planned for `v1beta1`.

### Docker Compose?

No. Write-back relies on a GitOps engine to apply what was committed, and
Compose has none.
