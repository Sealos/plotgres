locals {
  # From the object where the module creates it, so that Terraform keeps the order.
  namespace             = var.create_namespace ? kubernetes_namespace_v1.plotgres[0].metadata[0].name : var.namespace
  database_url_secret   = var.database_url_secret != null ? var.database_url_secret : { name = kubernetes_secret_v1.database_url[0].metadata[0].name, key = "DATABASE_URL" }
  encryption_key_secret = var.encryption_key_secret != null ? var.encryption_key_secret : { name = kubernetes_secret_v1.encryption_key[0].metadata[0].name, key = "PLOTGRES_ENCRYPTION_KEY" }
}

resource "kubernetes_namespace_v1" "plotgres" {
  count = var.create_namespace ? 1 : 0

  metadata {
    name = var.namespace
  }
}

# One Secret for each value, so that a new database password never touches the key.
# data_wo is write-only: the values are neither in the plan nor in the state.
resource "kubernetes_secret_v1" "database_url" {
  count = var.database_url_secret == null ? 1 : 0

  metadata {
    name      = "plotgres-database-url"
    namespace = local.namespace
  }
  data_wo          = { DATABASE_URL = var.database_url }
  data_wo_revision = var.database_url_revision
}

resource "kubernetes_secret_v1" "encryption_key" {
  count = var.encryption_key_secret == null ? 1 : 0

  metadata {
    name      = "plotgres-encryption-key"
    namespace = local.namespace
  }
  data_wo          = { PLOTGRES_ENCRYPTION_KEY = var.encryption_key }
  data_wo_revision = var.encryption_key_revision
}

resource "helm_release" "plotgres" {
  name      = "plotgres"
  namespace = local.namespace
  chart     = var.chart
  version   = var.plotgres_version
  # Seconds. A new version may have to change the database before it is ready.
  timeout = 600

  # The last one wins.
  values = [
    yamlencode(var.values),
    yamlencode({
      database      = { existingSecret = local.database_url_secret }
      encryptionKey = { existingSecret = local.encryption_key_secret }
      settings      = { publicUrl = var.public_url }
      # Kubernetes does not restart pods when a Secret changes, but does for these.
      podAnnotations = merge(
        var.database_url_secret == null ? { "database-url-revision" = tostring(var.database_url_revision) } : {},
        var.encryption_key_secret == null ? { "encryption-key-revision" = tostring(var.encryption_key_revision) } : {},
      )
    }),
  ]
}
