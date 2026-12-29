# Terraform

<!--
title: Install Plotgres on Kubernetes with Terraform
description: A Terraform and OpenTofu module that installs Plotgres in a Kubernetes cluster you already have, with its inputs, secrets and updates.
-->

This module installs Plotgres in a Kubernetes cluster that you already have. It installs the [Helm chart](kubernetes.md) in a namespace that exists, and creates the Secrets if you do not have them. You provide the PostgreSQL database (14 or later) where Plotgres keeps its own data.

You need Terraform or OpenTofu 1.11 or later, Kubernetes 1.30 or later, and `kubectl`. The first version of Plotgres with this module is 0.2.0.

## Install

1. Create an encryption key, and keep a copy outside the cluster, for example in a password manager. Plotgres encrypts the passwords of the databases you connect with it. **Without the key, nobody can read them again.**

   ```sh
   openssl rand -base64 32
   ```

2. Save this as `main.tf` in an empty folder. Replace `my-cluster` with the name of your cluster, which `kubectl config get-contexts` shows.

   <!-- x-release-please-start-version -->

   ```hcl
   terraform {
     required_version = ">= 1.11"

     required_providers {
       helm = {
         source  = "hashicorp/helm"
         version = "~> 3.0"
       }
       kubernetes = {
         source  = "hashicorp/kubernetes"
         version = "~> 3.0"
       }
     }
   }

   provider "kubernetes" {
     config_path    = "~/.kube/config"
     config_context = "my-cluster"
   }

   provider "helm" {
     kubernetes = {
       config_path    = "~/.kube/config"
       config_context = "my-cluster"
     }
   }

   variable "database_url" {
     type      = string
     sensitive = true
     ephemeral = true
   }

   variable "encryption_key" {
     type      = string
     sensitive = true
     ephemeral = true
   }

   module "plotgres" {
     source = "git::https://github.com/Sealos/plotgres.git//terraform?ref=v0.7.0"

     public_url     = "http://localhost:8080"
     database_url   = var.database_url
     encryption_key = var.encryption_key
   }

   output "setup_token_command" {
     value = module.plotgres.setup_token_command
   }
   ```

   <!-- x-release-please-end -->

3. Create the namespace. The module never creates or deletes it, so that nothing else in it can get lost:

   ```sh
   kubectl --context my-cluster create namespace plotgres
   ```

4. Give Terraform the address of the database and the key. [Encode special characters](configuration.md#the-database-address) in the password, for example `@` as `%40`. This asks for both, so that they do not end up in the history of your shell:

   ```sh
   printf 'Database address: ' && read -r TF_VAR_database_url &&
     printf 'Encryption key: ' && read -r TF_VAR_encryption_key &&
     export TF_VAR_database_url TF_VAR_encryption_key
   ```

5. Install it:

   ```sh
   terraform init
   terraform apply
   ```

   It is finished when Plotgres is ready. If it is not after ten minutes, `kubectl --namespace plotgres logs deployment/plotgres` says why.

   If the address or the key was wrong, correct it, and also [raise its number](#change-something). Otherwise Terraform keeps the first value.

Terraform needs both values each time you run `plan` or `apply`, because it does not store them. With [Secrets of your own](#secrets-of-your-own) it never needs them.

If you prefer to create the namespace with Terraform, do it outside the module:

```hcl
resource "kubernetes_namespace_v1" "plotgres" {
  metadata {
    name = "plotgres"
  }
  lifecycle {
    prevent_destroy = true
  }
}
```

Then write `namespace = kubernetes_namespace_v1.plotgres.metadata[0].name` in the module. `prevent_destroy` makes `terraform destroy` stop with an error, because it would delete everything in the namespace. To remove only Plotgres, delete the `module` block and its `output`, and run `terraform apply`.

The database user must be able to create a schema in the database, or to create tables in one that you made for it. Do not use the same user for the databases you analyse. The schema is called `plotgres`. For [another name](configuration.md#the-schema), use the input `database_schema`.

## Create the administrator

The first time, Plotgres asks for a token from its log. This prints the line with it:

```sh
eval "$(terraform output -raw setup_token_command)"
```

The command uses the current cluster of `kubectl`. Check that it is the right one with `kubectl config current-context`. The token is the text after `"setup_token":`, without the quotes. If nothing appears, there is already a user. An old token can still appear then, but it no longer works.

Make Plotgres reachable from your computer, and leave this running:

```sh
kubectl --namespace plotgres port-forward service/plotgres 8080:80
```

Open <http://localhost:8080>, and enter the token, your name, your email and a password. [Getting started](getting-started.md) goes on from there. Its example database is only for the installation with Compose.

## Production example

[This example](../terraform/examples/production/main.tf) has two pods, an ingress with TLS, a network policy, and Secrets that Terraform never sees. Everything in `values` goes to the chart as it is. The [guide of the chart](kubernetes.md#settings) explains the values. A misspelled one is an error.

First check with `kubectl config current-context` that `kubectl` uses the cluster where Terraform will install Plotgres. Then create the namespace:

```sh
kubectl create namespace plotgres
```

Create the Secret with the address of the database and the key. This asks for both:

```sh
(printf 'Database address: ' >&2 && read -r url && printf 'Encryption key: ' >&2 && read -r key &&
  printf 'PLOTGRES_DATABASE_URL=%s\nPLOTGRES_ENCRYPTION_KEY=%s\n' "$url" "$key" |
  kubectl --namespace plotgres create secret generic plotgres --from-env-file /dev/stdin)
```

Create the Secret with the certificate, unless a tool such as cert-manager does it:

```sh
kubectl --namespace plotgres create secret tls plotgres-tls --cert tls.crt --key tls.key
```

Then copy the example, and change these:

- `source`: the address with `git::` from [Install](#install).
- `plotgres.example.com`: your host name. The example has it three times.
- `trustedProxies`, `className` and the namespace `ingress-nginx`: those of your ingress. See [behind an ingress](kubernetes.md#behind-an-ingress-or-gateway).

Keep the state in a [backend](https://developer.hashicorp.com/terraform/language/backend) that your team shares and that encrypts it.

## Inputs

| Input | Default | Meaning |
|---|---|---|
| `public_url` | required | Address where people open Plotgres. It can have [a path](reverse-proxy.md#below-a-path) |
| `database_url` or `database_url_secret` | one is required | Address of the database, or an existing Secret with it: `{ name = "plotgres", key = "PLOTGRES_DATABASE_URL" }`. You can leave out this `key` |
| `encryption_key` or `encryption_key_secret` | one is required | The encryption key, or an existing Secret with it: `{ name = "plotgres", key = "PLOTGRES_ENCRYPTION_KEY" }`. You can leave out this `key` |
| `database_url_revision` | 1 | Raise it to apply a changed `database_url` |
| `database_schema` | `plotgres` | [Schema for the tables of Plotgres](configuration.md#the-schema) |
| `encryption_key_revision` | 1 | Raise it only to [replace the key](#replace-the-encryption-key) |
| `namespace` | `plotgres` | Namespace of Plotgres. It must exist |
| `plotgres_version` | that of the module | Version of Plotgres and its chart |
| `chart` | `oci://ghcr.io/sealos/charts/plotgres` | Address of the chart, for a copy in your own registry |
| `values` | `{}` | Further [values of the chart](kubernetes.md#settings). For a file, write `yamldecode(file("values.yaml"))` |

The module does not configure the providers `helm` and `kubernetes`. You do, as in the examples.

## Secrets and the state

Everyone who can read the state of Terraform can read what is in it.

| Value | In the state and in saved plans |
|---|---|
| `database_url`, `encryption_key` | **No.** They are write-only: Terraform sends them to Kubernetes and forgets them |
| Existing Secrets | Only their names and keys |
| `public_url`, `values` and the other inputs | **Yes**, as readable text. The state also has the list of objects and the notes of the chart |

So do not put a password into `values`, for example in `extraEnv`. Use a reference to a Secret there. The module refuses the values of the chart for the database address, the encryption key and previous keys.

This is only about the module. If you create the database or its password with Terraform too, those resources have a state of their own. The same is true for a key from `random_bytes` or `random_password`: it is in the state, and a new one replaces it if the resource is ever replaced. Create the key with `openssl` instead. If it has to come from Terraform, protect that resource with `lifecycle { prevent_destroy = true }`, encrypt the state, and keep a copy of the key somewhere else.

### Secrets of your own

`database_url_secret` and `encryption_key_secret` are the best choice if something else already manages your Secrets, or if several people or a pipeline run Terraform. The Secrets must be in the namespace of Plotgres. The [production example](#production-example) shows how to create one.

To move there from `database_url` and `encryption_key`:

1. Copy both values into one Secret called `plotgres`. The module refuses its own two Secrets here, because it deletes them in step 4:

   ```sh
   kubectl --namespace plotgres get secret plotgres-database-url plotgres-encryption-key \
     --output go-template='{{range .items}}{{range $name, $value := .data}}{{$name}}={{base64decode $value}}{{"\n"}}{{end}}{{end}}' |
     kubectl --namespace plotgres create secret generic plotgres --from-env-file /dev/stdin
   ```

2. Check the copy. `kubectl --namespace plotgres describe secret plotgres` must show `PLOTGRES_DATABASE_URL`, and `PLOTGRES_ENCRYPTION_KEY` with 44 bytes.
3. In the module, replace the two inputs with `database_url_secret = { name = "plotgres" }` and `encryption_key_secret = { name = "plotgres" }`.
4. Run `terraform apply`.

Terraform does not see when such a Secret changes. Restart the pods yourself:

```sh
kubectl --namespace plotgres rollout restart deployment/plotgres
```

## Change something

Change the configuration and run `terraform apply`. The pods are replaced one after the other, without an interruption.

A changed `database_url` has no effect until you also raise `database_url_revision`, because Terraform cannot compare it with the old one. This also restarts the pods:

```hcl
  database_url_revision = 2
```

The key has a number of its own, `encryption_key_revision`. So a wrong key in your shell does not replace the right one while its Secret exists. If the Secret has to be created again, for example because someone deleted it or you changed `namespace`, Terraform writes the key that you give it then.

### If the state is lost

Plotgres and its Secrets are still in the cluster. Do not import the Secrets of the module, because that writes their values into the new state.

1. Do steps 1 to 3 of [moving to Secrets of your own](#secrets-of-your-own). If you already used your own, there is nothing to do.
2. Tell Terraform about the installation. The last part is the namespace and the name:

   ```sh
   terraform init
   terraform import module.plotgres.helm_release.plotgres plotgres/plotgres
   terraform apply
   ```

3. When Plotgres works, delete the Secrets `plotgres-database-url` and `plotgres-encryption-key` if they exist.

### Replace the encryption key

Do it in this order, so that Plotgres can read everything that is encrypted at every moment. **The old key has to stay until step 6 says that nothing needs it.**

1. Create a new key and keep a copy outside the cluster. Run [this query](security.md#what-still-needs-the-old-key) in the database of Plotgres. If it shows more than one key, an older one is [still needed](security.md#replace-the-key) too.
2. Put the old and the new key into another Secret. If `values` already has `previousEncryptionKeys`, do not make a new one. Add both keys to the Secret that it names, with its name in [the commands of the guide of the chart](kubernetes.md#replace-the-encryption-key), and keep the keys that are there. Then restart the pods in place of step 3.

   ```sh
   (printf 'Old key: ' >&2 && read -r old && printf 'New key: ' >&2 && read -r new &&
     printf 'PLOTGRES_PREVIOUS_ENCRYPTION_KEYS=%s,%s\n' "$old" "$new" |
     kubectl --namespace plotgres create secret generic plotgres-previous-keys --from-env-file /dev/stdin)
   ```

3. Add it to `values`, and run `terraform apply` still with the old key:

   ```hcl
     values = {
       previousEncryptionKeys = { existingSecret = { name = "plotgres-previous-keys" } }
     }
   ```

4. Set `encryption_key` to the new key, raise `encryption_key_revision`, and run `terraform apply`.
5. Bring everything over to the new key:
   - Open each connection in Plotgres and save it. This encrypts its password, its other keys, and the key with which a database [checks who runs a query](security.md#let-the-database-check-it).
   - Under **Settings**, save Slack, and each address for Microsoft Teams and webhooks with **Change** and **Save**, if they were entered there.
   - Everybody with a [second factor](security.md#two-factor-authentication-2fa) has to sign in once with a code from their app.
   - [Replace the keys of other sites](embedding.md#stop-it) that show your dashboards. Saving does not help for them.
6. **Check that nothing needs an older key any more**, with [the same query](security.md#what-still-needs-the-old-key). Go on when only one key is left: that of the connections that you just saved. This can take weeks, until the last person has signed in. [Some second factors](security.md#second-factors-that-stay-with-the-old-key) may stay, and an administrator can reset others.
7. Remove `previousEncryptionKeys` from `values`, run `terraform apply`, and delete the Secret `plotgres-previous-keys`. If something still needed it, see [what stops working](security.md#if-the-old-key-is-removed-too-early): connections, Slack, Microsoft Teams, webhooks, second factors and other sites. Add the old key again then.

**If somebody may have seen the old key**, new encryption is not enough: [make new what it protected](security.md#if-somebody-may-have-seen-the-old-key), such as the passwords of the databases.

If the key is in a Secret of your own, follow [the guide of the chart](kubernetes.md#replace-the-encryption-key), and change `values` where it says `helm upgrade`.

## Update

The module, the chart and Plotgres have the same version, so one number updates all three.

1. Read the [release notes](https://github.com/Sealos/plotgres/releases), and [back up the database](installation.md#with-your-own-postgresql).
2. Change the version after `?ref=` in `source`.
3. Run `terraform init` and `terraform apply`.

**You cannot go back** to an older version once the database has changed. Restore the backup first. What happens during an update is in [the guide of the chart](kubernetes.md#upgrades).

If Terraform reports that the time is over, the update still continues in the cluster. Follow it with `kubectl --namespace plotgres logs deployment/plotgres`, and run `terraform apply` again when it is ready.

## Remove

**First check that you have a copy of the encryption key**, if you want to keep the data. This deletes the Secret with it:

```sh
terraform destroy
```

This removes Plotgres and the Secrets that the module created. The namespace, Secrets of your own and the database stay. [Remove](installation.md#remove) says how to delete the data.
