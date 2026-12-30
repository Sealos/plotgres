# Terraform

<!--
title: Install Plotgres on Kubernetes with Terraform
description: Install Plotgres in an existing Kubernetes cluster with a Terraform and OpenTofu module. Covers its inputs, secrets, state, updates and removal.
-->

Use this module to install Plotgres in a Kubernetes cluster you already have. It installs the [Helm chart](kubernetes.md) in an existing namespace, and creates the Secrets unless you bring your own. You provide the PostgreSQL database (14 or later) where Plotgres keeps its own data.

You need Terraform or OpenTofu 1.11 or later, Kubernetes 1.30 or later, and `kubectl`. The module requires Plotgres 0.2.0 or later.

## Install

1. Create an encryption key, and keep a copy outside the cluster, for example in a password manager. Plotgres uses it to encrypt the passwords of the databases you connect. **If you lose the key, those passwords can't be recovered.**

   ```sh
   openssl rand -base64 32
   ```

2. Save this as `main.tf` in an empty folder. Replace `my-cluster` with the name of your context, as shown by `kubectl config get-contexts`.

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

3. Create the namespace. The module never creates or deletes it, so anything else you keep there is safe:

   ```sh
   kubectl --context my-cluster create namespace plotgres
   ```

4. Set the database URL and the key as env variables. Special characters in the password must be [percent-encoded](configuration.md#the-database-address), for example `@` as `%40`. These commands prompt for both values, which keeps them out of your shell history:

   ```sh
   printf 'Database address: ' && read -r TF_VAR_database_url &&
     printf 'Encryption key: ' && read -r TF_VAR_encryption_key &&
     export TF_VAR_database_url TF_VAR_encryption_key
   ```

5. Install Plotgres:

   ```sh
   terraform init
   terraform apply
   ```

   `terraform apply` waits until Plotgres is ready, and fails if that takes more than ten minutes. To see why, run `kubectl --namespace plotgres logs deployment/plotgres`.

   If the database URL or the key was wrong, correct it and [raise its revision](#change-something), because Terraform otherwise keeps the first value.

Terraform doesn't store these two values, so it needs them every time you run `plan` or `apply`. You can avoid that by [using your own Secrets](#secrets-of-your-own).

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

Then set `namespace = kubernetes_namespace_v1.plotgres.metadata[0].name` in the module. Deleting a namespace deletes everything in it, so `prevent_destroy` makes `terraform destroy` stop with an error. To remove only Plotgres, delete the `module` block and its `output`, and run `terraform apply`.

The database user needs permission to create a schema in the database, or to create tables in a schema you've already made for it. Don't use the same user for the databases you analyse. The schema is called `plotgres` unless you set [another name](configuration.md#the-schema) with the input `database_schema`.

## Create the administrator

On the first visit, Plotgres asks for a setup token, which it writes to its log. Print the line that contains it:

```sh
eval "$(terraform output -raw setup_token_command)"
```

The command uses your current `kubectl` context, so first run `kubectl config current-context` to check that it is the right one. The token is the text after `"setup_token":`, without the quotes. If a user already exists, the command prints nothing, or an old token that no longer works.

Forward a port to Plotgres, and leave this running:

```sh
kubectl --namespace plotgres port-forward service/plotgres 8080:80
```

Open <http://localhost:8080>, and enter the token, your name, your email and a password. Then continue with [Getting started](getting-started.md). To try its example database, follow the instructions for an installation without Compose.

## Production example

[This example](../terraform/examples/production/main.tf) runs two pods behind an ingress with TLS, adds a network policy, and uses Secrets that Terraform never sees. Everything in `values` is passed to the chart, and a misspelled name causes an error. The Kubernetes guide lists [all settings of the chart](kubernetes.md#settings).

Run `kubectl config current-context` to make sure that `kubectl` points to the cluster where Terraform will install Plotgres. Then create the namespace:

```sh
kubectl create namespace plotgres
```

Create the Secret with the database URL and the key. The command prompts for both:

```sh
(printf 'Database address: ' >&2 && read -r url && printf 'Encryption key: ' >&2 && read -r key &&
  printf 'PLOTGRES_DATABASE_URL=%s\nPLOTGRES_ENCRYPTION_KEY=%s\n' "$url" "$key" |
  kubectl --namespace plotgres create secret generic plotgres --from-env-file /dev/stdin)
```

Create the Secret with the certificate, unless a tool such as cert-manager does it for you:

```sh
kubectl --namespace plotgres create secret tls plotgres-tls --cert tls.crt --key tls.key
```

Copy the example and change these values:

- `source`: use the `git::` address from [Install](#install).
- `plotgres.example.com`: your host name, in three places.
- `trustedProxies`, `className` and the namespace `ingress-nginx`: the values for your ingress. See [Behind an ingress or gateway](kubernetes.md#behind-an-ingress-or-gateway).

Keep the state in an encrypted [backend](https://developer.hashicorp.com/terraform/language/backend) that your team shares.

## Inputs

| Input | Default | Meaning |
|---|---|---|
| `public_url` | required | Address where people open Plotgres. It can include [a path](reverse-proxy.md#below-a-path) |
| `database_url` or `database_url_secret` | one is required | Database URL, or an existing Secret that contains it: `{ name = "plotgres", key = "PLOTGRES_DATABASE_URL" }`. This `key` is the default, so you can leave it out |
| `encryption_key` or `encryption_key_secret` | one is required | Encryption key, or an existing Secret that contains it: `{ name = "plotgres", key = "PLOTGRES_ENCRYPTION_KEY" }`. This `key` is the default, so you can leave it out |
| `database_url_revision` | 1 | Raise it to apply a changed `database_url` |
| `database_schema` | `plotgres` | [Schema for the tables of Plotgres](configuration.md#the-schema) |
| `encryption_key_revision` | 1 | Raise it only to [replace the key](#replace-the-encryption-key) or to correct a wrong one during installation |
| `namespace` | `plotgres` | Namespace for Plotgres. It must exist |
| `plotgres_version` | same as the module | Version of Plotgres and its chart |
| `chart` | `oci://ghcr.io/sealos/charts/plotgres` | Address of the chart, if you keep a copy in your own registry |
| `values` | `{}` | Other [values for the chart](kubernetes.md#settings). To load a file, use `yamldecode(file("values.yaml"))` |

You have to configure the `helm` and `kubernetes` providers yourself, as in the examples.

## Secrets and the state

Anyone who can read the Terraform state can read the values stored in it.

| Value | In the state and in saved plans |
|---|---|
| `database_url`, `encryption_key` | No. They are write-only: Terraform sends them to Kubernetes without storing them |
| Existing Secrets | Only their names and keys |
| `public_url`, `values` and the other inputs | Yes, in plain text. The state also contains the list of Kubernetes objects and the chart's notes |

Don't put passwords in `values`, for example in `extraEnv`. Reference a Secret there instead. The module rejects the chart's own settings for the database URL, the encryption key and the values of previous keys, but it doesn't look for secrets anywhere else in `values`.

If you also create the database or its password with Terraform, those resources may store secrets in the state. An encryption key from `random_bytes` or `random_password` is always in the state, and you get a different key if that resource is ever replaced. Create the key with `openssl` instead. If it has to come from Terraform, protect the resource with `lifecycle { prevent_destroy = true }`, encrypt the state, and keep a copy of the key somewhere else.

<a id="secrets-of-your-own"></a>

### Use your own Secrets

Use `database_url_secret` and `encryption_key_secret` if another tool already manages your Secrets, or if several people or a pipeline run Terraform. The Secrets must be in the same namespace as Plotgres. The [production example](#production-example) shows how to create one.

To switch from `database_url` and `encryption_key`:

1. Copy both values into a new Secret called `plotgres`. The module doesn't accept the two Secrets it created itself, because it deletes them in step 4:

   ```sh
   kubectl --namespace plotgres get secret plotgres-database-url plotgres-encryption-key \
     --output go-template='{{range .items}}{{range $name, $value := .data}}{{$name}}={{base64decode $value}}{{"\n"}}{{end}}{{end}}' |
     kubectl --namespace plotgres create secret generic plotgres --from-env-file /dev/stdin
   ```

2. Check the copy with `kubectl --namespace plotgres describe secret plotgres`. It must list `PLOTGRES_DATABASE_URL`, and `PLOTGRES_ENCRYPTION_KEY` with 44 bytes.
3. In the module, replace the two inputs with `database_url_secret = { name = "plotgres" }` and `encryption_key_secret = { name = "plotgres" }`.
4. Run `terraform apply`.

Terraform doesn't notice when the content of your own Secret changes, so restart the pods yourself:

```sh
kubectl --namespace plotgres rollout restart deployment/plotgres
```

<a id="change-something"></a>

## Change the configuration

Edit the configuration and run `terraform apply`. By default, the pods are replaced one after the other, without downtime.

Terraform doesn't store `database_url`, so it can't tell when the value has changed. To apply a new one, raise `database_url_revision` too. This also restarts the pods:

```hcl
  database_url_revision = 2
```

The key has a separate input, `encryption_key_revision`. Until you raise it, a wrong key in your shell can't overwrite the right one in an existing Secret. If the Secret has to be recreated, for example because someone deleted it or you changed `namespace`, Terraform writes whatever key you provide at that moment.

### If the state is lost

Plotgres and its Secrets are still in the cluster. Don't import the Secrets that the module created, because that writes their values to the new state.

1. Follow steps 1 to 3 of [Use your own Secrets](#secrets-of-your-own). Skip this if you already use your own.
2. Import the installation. The last argument is the namespace and the name of the release:

   ```sh
   terraform init
   terraform import module.plotgres.helm_release.plotgres plotgres/plotgres
   terraform apply
   ```

3. Once Plotgres works, delete the Secrets `plotgres-database-url` and `plotgres-encryption-key` if they exist.

### Replace the encryption key

Follow the steps in this order, so that Plotgres can read all encrypted data throughout. **Keep the old key until step 6 shows that nothing needs it.**

If the key is in your own Secret, follow [the Kubernetes guide](kubernetes.md#replace-the-encryption-key) instead. Where it tells you to run `helm upgrade`, change `values` and run `terraform apply`.

1. Create a new key and keep a copy outside the cluster. Run [this query](security.md#what-still-needs-the-old-key) in the database of Plotgres. If it shows more than one key, an older one is [still needed](security.md#replace-the-key) too.
2. Put the old and the new key into a separate Secret. If `values` already contains `previousEncryptionKeys`, don't create another one. Instead, add both keys to the Secret it names and keep those already there, using [the commands in the Kubernetes guide](kubernetes.md#replace-the-encryption-key) with the name of that Secret. Then restart the pods and skip step 3.

   ```sh
   (printf 'Old key: ' >&2 && read -r old && printf 'New key: ' >&2 && read -r new &&
     printf 'PLOTGRES_PREVIOUS_ENCRYPTION_KEYS=%s,%s\n' "$old" "$new" |
     kubectl --namespace plotgres create secret generic plotgres-previous-keys --from-env-file /dev/stdin)
   ```

3. Add the Secret to `values`, and run `terraform apply`, still with the old key:

   ```hcl
     values = {
       previousEncryptionKeys = { existingSecret = { name = "plotgres-previous-keys" } }
     }
   ```

4. Set `encryption_key` to the new key, raise `encryption_key_revision`, and run `terraform apply`.
5. Encrypt everything with the new key:
   - Open each connection in Plotgres and save it. This encrypts its password, its client and SSH keys, and the key with which a database [checks who runs a query](security.md#let-the-database-check-it).
   - Under **Settings**, save the settings for Slack and the AI SQL assistant, if you entered them there. For each Microsoft Teams and webhook address, click **Change**, then **Save**. Skip whatever is set through `values`.
   - Everyone with a [second factor](security.md#two-factor-authentication-2fa) has to sign in once with a code from their app. A recovery code doesn't count.
   - [Replace the keys of other sites](embedding.md#stop-it) that embed your dashboards. Saving them again isn't enough.

   Lookup tables are converted automatically when the pods start with the new key.
6. Run [the same query](security.md#what-still-needs-the-old-key) again until only the new key is left. It is the one listed with the connections you just saved. This can take weeks, because everyone with a second factor has to sign in first. If someone doesn't, an administrator can reset their second factor. [Some second factors](security.md#second-factors-that-stay-with-the-old-key) may stay with the old key.
7. Remove `previousEncryptionKeys` from `values`, run `terraform apply`, and delete the Secret `plotgres-previous-keys`. If [something stops working](security.md#if-the-old-key-is-removed-too-early), such as connections, Slack, Microsoft Teams, webhooks, the AI SQL assistant, second factors or embedded dashboards, add the old key to `previousEncryptionKeys` again. Keep a copy of the old key for as long as you have backups from before the change.

If someone may have seen the old key, replacing it isn't enough. You also have to [change what it protected](security.md#if-somebody-may-have-seen-the-old-key), such as the database passwords.

## Update

The module, the chart and Plotgres share one version number, so you update all three together.

1. Read the [release notes](https://github.com/Sealos/plotgres/releases), and [back up the database](installation.md#with-your-own-postgresql).
2. Change the version after `?ref=` in `source`.
3. Run `terraform init` and `terraform apply`.

Once an update has changed the database, you can't go back to an older version without restoring the backup first. [The Kubernetes guide](kubernetes.md#upgrades) describes what happens during an update, and which versions need extra care.

If Terraform reports a timeout, the update still continues in the cluster. Follow it with `kubectl --namespace plotgres logs deployment/plotgres`, and run `terraform apply` again when Plotgres is ready.

## Remove

`terraform destroy` removes Plotgres and the Secrets that the module created, including the one with the encryption key. **If you want to keep the data, make sure you have a copy of the key first.**

```sh
terraform destroy
```

The namespace, your own Secrets and the database are kept. To delete the data too, see [Remove](installation.md#remove).
