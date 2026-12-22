# Terraform module for Plotgres

Installs the [Helm chart of Plotgres](../charts/plotgres) in a namespace of your Kubernetes cluster, and creates its Secrets if you do not have them.

```hcl
module "plotgres" {
  source = "git::https://github.com/Sealos/plotgres.git//terraform?ref=v<version>"

  public_url            = "https://plotgres.example.com"
  database_url_secret   = { name = "plotgres" }
  encryption_key_secret = { name = "plotgres" }
}
```

The [guide](../docs/terraform.md) explains the inputs, what ends up in the state, updates and removal. There are two complete examples: [minimal](examples/minimal/main.tf), and [production](examples/production/main.tf) with an ingress and TLS.

Plotgres is source-available under the Apache License 2.0 with the Commons Clause.
