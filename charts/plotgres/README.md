# Plotgres

A lightweight, self-hosted business intelligence tool for teams that use PostgreSQL. It runs as one container and keeps its own data in a PostgreSQL database that you provide.

```sh
helm install plotgres oci://ghcr.io/sealos/charts/plotgres --namespace plotgres \
  --set database.existingSecret.name=plotgres \
  --set encryptionKey.existingSecret.name=plotgres
```

The [guide](https://github.com/Sealos/plotgres/blob/master/docs/kubernetes.md) shows how to create that Secret, sign in, put Plotgres behind an ingress, upgrade and replace the encryption key.

`helm show values oci://ghcr.io/sealos/charts/plotgres` lists every value.

Plotgres is source-available under the Apache License 2.0 with the Commons Clause.
