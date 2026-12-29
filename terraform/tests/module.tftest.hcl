# No cluster is needed: the providers are replaced by mocks.
mock_provider "helm" {}
mock_provider "kubernetes" {}

variables {
  public_url     = "https://plotgres.example.com"
  database_url   = "postgres://plotgres:hunter2@postgres.example.com:5432/plotgres"
  encryption_key = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
}

run "creates_the_secrets" {
  assert {
    condition     = kubernetes_secret_v1.database_url[0].metadata[0].namespace == "plotgres" && kubernetes_secret_v1.encryption_key[0].metadata[0].namespace == "plotgres"
    error_message = "The Secrets are not in the namespace."
  }
  assert {
    condition     = kubernetes_secret_v1.database_url[0].data_wo_revision == 1 && kubernetes_secret_v1.encryption_key[0].data_wo_revision == 1
    error_message = "The Secrets have no revision."
  }
  assert {
    condition     = yamldecode(helm_release.plotgres.values[1]).database.existingSecret == { name = "plotgres-database-url", key = "PLOTGRES_DATABASE_URL" }
    error_message = "The chart does not use the Secret with the address of the database."
  }
  assert {
    condition     = yamldecode(helm_release.plotgres.values[1]).encryptionKey.existingSecret == { name = "plotgres-encryption-key", key = "PLOTGRES_ENCRYPTION_KEY" }
    error_message = "The chart does not use the Secret with the encryption key."
  }
  assert {
    condition     = yamldecode(helm_release.plotgres.values[1]).settings.publicUrl == "https://plotgres.example.com"
    error_message = "The chart does not get the public URL."
  }
}

run "passes_the_schema" {
  variables {
    database_schema = "My \"BI\" data"
  }
  assert {
    condition     = yamldecode(helm_release.plotgres.values[1]).database == { existingSecret = { name = "plotgres-database-url", key = "PLOTGRES_DATABASE_URL" }, schema = "My \"BI\" data" }
    error_message = "The chart does not get the name of the schema."
  }
}

run "refuses_a_reserved_schema" {
  command = plan
  variables {
    database_schema = "pg_plotgres"
  }
  expect_failures = [var.database_schema]
}

run "refuses_a_schema_that_others_use" {
  command = plan
  variables {
    database_schema = "public"
  }
  expect_failures = [var.database_schema]
}

run "refuses_an_empty_schema" {
  command = plan
  variables {
    database_schema = ""
  }
  expect_failures = [var.database_schema]
}

run "refuses_a_long_schema" {
  command = plan
  variables {
    database_schema = "öööööööööööööööööööööööööööööööö"
  }
  expect_failures = [var.database_schema]
}

run "refuses_a_schema_with_a_space_at_the_end" {
  command = plan
  variables {
    database_schema = "reports "
  }
  expect_failures = [var.database_schema]
}

run "refuses_a_schema_with_a_line_break" {
  command = plan
  variables {
    database_schema = "a\nb"
  }
  expect_failures = [var.database_schema]
}

run "refuses_a_schema_with_two_dollar_signs" {
  command = plan
  variables {
    database_schema = "a$$b"
  }
  expect_failures = [var.database_schema]
}

run "accepts_a_schema_of_63_bytes" {
  command = plan
  variables {
    database_schema = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
  }
}

run "installs_the_version_of_this_repository" {
  assert {
    condition     = helm_release.plotgres.version == yamldecode(file("../charts/plotgres/Chart.yaml")).version
    error_message = "The default of plotgres_version is not the version of the chart. release-please sets both."
  }
  assert {
    condition     = helm_release.plotgres.chart == "oci://ghcr.io/sealos/charts/plotgres"
    error_message = "The chart is not the published one."
  }
}

run "a_new_database_url_restarts_the_pods_and_keeps_the_key" {
  variables {
    database_url_revision = 2
  }
  assert {
    condition     = kubernetes_secret_v1.database_url[0].data_wo_revision == 2 && kubernetes_secret_v1.encryption_key[0].data_wo_revision == 1
    error_message = "Only the Secret with the address of the database must be written again."
  }
  assert {
    condition     = yamldecode(helm_release.plotgres.values[1]).podAnnotations == { "database-url-revision" = "2", "encryption-key-revision" = "1" }
    error_message = "The pods do not restart."
  }
}

run "uses_existing_secrets" {
  variables {
    namespace             = "analytics"
    database_url          = null
    database_url_secret   = { name = "postgres", key = "uri" }
    encryption_key        = null
    encryption_key_secret = { name = "keys" }
  }
  assert {
    condition     = length(kubernetes_secret_v1.database_url) + length(kubernetes_secret_v1.encryption_key) == 0
    error_message = "The module creates objects that exist already."
  }
  assert {
    condition     = helm_release.plotgres.namespace == "analytics"
    error_message = "The release is in another namespace."
  }
  assert {
    condition     = yamldecode(helm_release.plotgres.values[1]).database.existingSecret == { name = "postgres", key = "uri" }
    error_message = "The chart does not use the Secret with the address of the database."
  }
  assert {
    condition     = yamldecode(helm_release.plotgres.values[1]).encryptionKey.existingSecret == { name = "keys", key = "PLOTGRES_ENCRYPTION_KEY" }
    error_message = "The chart does not use the Secret with the encryption key."
  }
}

run "passes_further_values_on" {
  variables {
    values = { replicaCount = 2, settings = { logLevel = "debug" } }
  }
  assert {
    condition     = yamldecode(helm_release.plotgres.values[0]) == { replicaCount = 2, settings = { logLevel = "debug" } }
    error_message = "The values are lost or changed."
  }
}

run "refuses_no_database" {
  command = plan
  variables {
    database_url = null
  }
  expect_failures = [var.database_url]
}

run "refuses_two_databases" {
  command = plan
  variables {
    database_url_secret = { name = "plotgres" }
  }
  expect_failures = [var.database_url]
}

run "refuses_another_kind_of_database" {
  command = plan
  variables {
    database_url = "mysql://user:hunter2@host"
  }
  expect_failures = [var.database_url]
}

run "refuses_a_second_public_url" {
  command = plan
  variables {
    values = { settings = { publicUrl = "https://other.example.com" } }
  }
  expect_failures = [var.values]
}

run "refuses_its_own_secret_as_an_existing_one" {
  command = plan
  variables {
    encryption_key        = null
    encryption_key_secret = { name = "plotgres-encryption-key" }
  }
  expect_failures = [var.encryption_key_secret]
}

run "refuses_its_own_secret_as_an_existing_database_url" {
  command = plan
  variables {
    database_url        = null
    database_url_secret = { name = "plotgres-database-url" }
  }
  expect_failures = [var.database_url_secret]
}

run "refuses_no_encryption_key" {
  command = plan
  variables {
    encryption_key = null
  }
  expect_failures = [var.encryption_key]
}

run "refuses_two_encryption_keys" {
  command = plan
  variables {
    encryption_key_secret = { name = "plotgres" }
  }
  expect_failures = [var.encryption_key]
}

run "refuses_an_invalid_encryption_key" {
  command = plan
  variables {
    encryption_key = "hunter2"
  }
  expect_failures = [var.encryption_key]
}

run "refuses_a_public_url_with_a_query" {
  command = plan
  variables {
    public_url = "https://example.com/plotgres?a=b"
  }
  expect_failures = [var.public_url]
}

run "refuses_a_version_range" {
  command = plan
  variables {
    plotgres_version = "~> 0.1"
  }
  expect_failures = [var.plotgres_version]
}

run "refuses_a_database_in_the_values" {
  command = plan
  variables {
    values = { database = { url = "postgres://plotgres:hunter2@host/plotgres" } }
  }
  expect_failures = [var.values]
}

run "refuses_previous_keys_in_the_values" {
  command = plan
  variables {
    values = { previousEncryptionKeys = { values = ["AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="] } }
  }
  expect_failures = [var.values]
}
