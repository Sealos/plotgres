# Terraform

This module installs Plotgres in a Kubernetes cluster that you already have. It creates the namespace and the Secrets, and installs the [Helm chart](kubernetes.md). You provide the PostgreSQL database (14 or later) where Plotgres keeps its own data.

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
     source = "git::https://github.com/Sealos/plotgres.git//terraform?ref=v0.2.0"

     public_url     = "http://localhost:8080"
     database_url   = var.database_url
     encryption_key = var.encryption_key
   }

   output "setup_token_command" {
     value = module.plotgres.setup_token_command
   }
   ```

   <!-- x-release-please-end -->

3. Give Terraform the address of the database and the key. [Encode special characters](configuration.md#the-database-address) in the password, for example `@` as `%40`. This asks for both, so that they do not end up in the history of your shell:

   ```sh
   printf 'Database address: ' && read -r TF_VAR_database_url && export TF_VAR_database_url
   printf 'Encryption key: ' && read -r TF_VAR_encryption_key && export TF_VAR_encryption_key
   ```

4. Install it:

   ```sh
   terraform init
   terraform apply
   ```

   It is finished when Plotgres is ready. If it is not after ten minutes, `kubectl --namespace plotgres logs deployment/plotgres` says why.

   If the address or the key was wrong, correct it, and also [raise its number](#change-something). Otherwise Terraform keeps the first value.

Terraform needs both values each time you run `plan` or `apply`, because it does not store them. With [Secrets of your own](#secrets-of-your-own) it never needs them.

The database user must be able to create a schema in the database. Do not use the same user for the databases you analyse.

## Create the administrator

The first time, Plotgres asks for a token from its log. This prints the line with it:

```sh
eval "$(terraform output -raw setup_token_command)"
```

The command uses the current cluster of `kubectl`. Check that it is the right one with `kubectl config current-context`. The token is the text after `"setup_token":`, without the quotes. If nothing appears, there is already a user.

Make Plotgres reachable from your computer, and leave this running:

```sh
kubectl --namespace plotgres port-forward service/plotgres 8080:80
```

Open <http://localhost:8080>, and enter the token, your name, your email and a password. [Getting started](getting-started.md) goes on from there. Its example database is only for the installation with Compose.

## Production example

[This example](../terraform/examples/production/main.tf) has two pods, an ingress with TLS, a network policy, and Secrets that Terraform never sees. Everything in `values` goes to the chart as it is. The [guide of the chart](kubernetes.md#settings) explains the values. A misspelled one is an error.

First check with `kubectl config current-context` that `kubectl` uses the cluster where Terraform will install Plotgres. Then create the namespace, the Secret with both values, and the one with the certificate. If a tool such as cert-manager creates the certificate, leave out the last command:

```sh
kubectl create namespace plotgres
kubectl --namespace plotgres create secret generic plotgres \
  --from-literal DATABASE_URL='postgres://plotgres:PASSWORD@postgres.example.com:5432/plotgres?sslmode=verify-full' \
  --from-literal PLOTGRES_ENCRYPTION_KEY='KEY'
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
| `public_url` | required | Address where people open Plotgres |
| `database_url` or `database_url_secret` | one is required | Address of the database, or an existing Secret with it: `{ name = "plotgres", key = "DATABASE_URL" }`. You can leave out this `key` |
| `encryption_key` or `encryption_key_secret` | one is required | The encryption key, or an existing Secret with it: `{ name = "plotgres", key = "PLOTGRES_ENCRYPTION_KEY" }`. You can leave out this `key` |
| `database_url_revision` | 1 | Raise it to apply a changed `database_url` |
| `encryption_key_revision` | 1 | Raise it only to [replace the key](#replace-the-encryption-key) |
| `namespace` | `plotgres` | Namespace of Plotgres. Do not [change it later](#change-something) |
| `create_namespace` | `true` | Creates the namespace, and deletes it on `destroy`. Use `false` if it exists. Do not change it from `true` to `false` later: that deletes the namespace with everything in it |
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

`database_url_secret` and `encryption_key_secret` are the best choice if something else already manages your Secrets, or if several people or a pipeline run Terraform. The Secrets must be in the namespace of Plotgres. For a new installation, create the namespace and the Secrets first, and set `create_namespace = false`, as in the [production example](#production-example).

**If the module already created the namespace, do not just change `create_namespace`.** Terraform would delete the namespace with everything in it. Move to your own Secrets like this:

1. Create your Secret in the namespace, with the **same** encryption key as now. Give it a name other than `plotgres-database-url` and `plotgres-encryption-key`, which the module deletes in step 3.
2. If you also want to manage the namespace yourself, make Terraform forget it without deleting it, and set `create_namespace = false`:

   ```sh
   terraform state rm 'module.plotgres.kubernetes_namespace_v1.plotgres[0]'
   ```

3. Replace `database_url` and `encryption_key` with `database_url_secret` and `encryption_key_secret`. Run `terraform apply`, and check before you confirm that the plan does not delete the namespace.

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

The key has a number of its own, `encryption_key_revision`. So a wrong key in your shell does not replace the right one while its Secret exists. If the Secret has to be created again, for example because someone deleted it, Terraform writes the key that you give it then.

**Do not change `namespace` later.** Terraform would delete the old namespace with everything in it, and install Plotgres again in the new one.

If the state is lost, do not import the Secrets of the module, because that can write their values into the new state. Use them as [Secrets of your own](#secrets-of-your-own) instead. Plotgres itself is still installed, so tell Terraform about it before you apply:

```sh
terraform import module.plotgres.helm_release.plotgres plotgres/plotgres
```

The last part is the namespace and the name of the installation.

### Replace the encryption key

Do it in this order, so that Plotgres can read all passwords at every moment.

1. Create a new key and keep a copy outside the cluster.
2. Put the old and the new key into another Secret:

   ```sh
   kubectl --namespace plotgres create secret generic plotgres-previous-keys \
     --from-literal PLOTGRES_PREVIOUS_ENCRYPTION_KEYS='OLD KEY,NEW KEY'
   ```

3. Add it to `values`, and run `terraform apply` still with the old key:

   ```hcl
     values = {
       previousEncryptionKeys = { existingSecret = { name = "plotgres-previous-keys" } }
     }
   ```

4. Set `encryption_key` to the new key, raise `encryption_key_revision`, and run `terraform apply`.
5. Open each connection in Plotgres and save it, which encrypts its password with the new key.
6. Remove `previousEncryptionKeys` from `values`, run `terraform apply`, and delete the Secret `plotgres-previous-keys`. A connection that was not saved in step 5 then needs its password again.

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

This removes Plotgres and the Secrets that the module created. If the module created the namespace, it deletes the namespace too, **with everything else in it**. Otherwise the namespace and Secrets of your own stay. The database always stays. [Remove](installation.md#remove) says how to delete the data.
