variable "public_url" {
  description = "Address where people open Plotgres, such as https://plotgres.example.com. Signing in needs https://, except at an http:// address given here."
  type        = string
  nullable    = false

  validation {
    condition     = can(regex("^https?://[^/@?#\\s]+(/[A-Za-z0-9._~-]*[A-Za-z0-9_~-][A-Za-z0-9._~-]*)*/?$", var.public_url))
    error_message = "public_url must be an address without a password, such as https://plotgres.example.com or https://example.com/analytics."
  }
}

# -- Database of Plotgres itself -------------------------------------------------

variable "database_url_secret" {
  description = "An existing Secret with the address of the database, in the namespace of Plotgres. Use this or database_url."
  type = object({
    name = string
    key  = optional(string, "PLOTGRES_DATABASE_URL")
  })
  default = null

  validation {
    condition     = !contains(["plotgres-database-url", "plotgres-encryption-key"], try(var.database_url_secret.name, ""))
    error_message = "The Secrets plotgres-database-url and plotgres-encryption-key belong to the module, which deletes them when you use one of your own. Copy the Secret to another name first."
  }
}

variable "database_url" {
  description = "Address of the PostgreSQL database where Plotgres keeps its own data, such as postgres://user:password@host:5432/plotgres?sslmode=verify-full. The module writes it to a Secret, not to the state."
  type        = string
  default     = null
  sensitive   = true
  ephemeral   = true

  validation {
    condition     = (var.database_url == null) != (var.database_url_secret == null)
    error_message = "Set exactly one of database_url and database_url_secret."
  }
  validation {
    condition     = var.database_url == null || can(regex("^postgres(ql)?://\\S+$", var.database_url))
    error_message = "database_url must start with postgres:// or postgresql:// and have no spaces or line breaks."
  }
}

variable "database_url_revision" {
  description = "Raise this number to apply a changed database_url. Terraform cannot see the change by itself, because it does not store the value."
  type        = number
  default     = 1
  nullable    = false

  validation {
    condition     = var.database_url_revision >= 1 && floor(var.database_url_revision) == var.database_url_revision
    error_message = "database_url_revision must be a whole number from 1."
  }
}

variable "database_schema" {
  description = "Schema of the database for the tables of Plotgres. Without it, plotgres. If you change it later, rename the schema first, as in the guide of the configuration. Otherwise Plotgres starts without its data."
  type        = string
  default     = null

  validation {
    condition     = var.database_schema == null || try(length(var.database_schema) > 0 && !startswith(var.database_schema, "pg_") && !contains(["public", "information_schema"], var.database_schema), false)
    error_message = "database_schema must be the name of a schema only for Plotgres: not public or information_schema, and nothing that starts with pg_."
  }
  validation {
    # 63 bytes are 84 characters in base64.
    condition     = var.database_schema == null || try(length(base64encode(var.database_schema)) <= 84, false)
    error_message = "database_schema can have at most 63 bytes, because PostgreSQL cuts longer names."
  }
  validation {
    condition     = var.database_schema == null || try(trimspace(var.database_schema) == var.database_schema && !can(regex("\\p{Cc}|[$][$]", var.database_schema)), false)
    error_message = "database_schema must not start or end with a space, and must not contain control characters or two dollar signs in a row."
  }
}

# -- Encryption key --------------------------------------------------------------

variable "encryption_key_secret" {
  description = "An existing Secret with the encryption key, in the namespace of Plotgres. Use this or encryption_key."
  type = object({
    name = string
    key  = optional(string, "PLOTGRES_ENCRYPTION_KEY")
  })
  default = null

  validation {
    condition     = !contains(["plotgres-database-url", "plotgres-encryption-key"], try(var.encryption_key_secret.name, ""))
    error_message = "The Secrets plotgres-database-url and plotgres-encryption-key belong to the module, which deletes them when you use one of your own. Copy the Secret to another name first."
  }
}

variable "encryption_key" {
  description = "Key that encrypts the passwords of the databases you connect: 32 bytes in base64, from openssl rand -base64 32. Keep a copy, because those passwords cannot be read without it. The module writes it to a Secret, not to the state."
  type        = string
  default     = null
  sensitive   = true
  ephemeral   = true

  validation {
    condition     = (var.encryption_key == null) != (var.encryption_key_secret == null)
    error_message = "Set exactly one of encryption_key and encryption_key_secret."
  }
  validation {
    condition     = var.encryption_key == null || can(regex("^[A-Za-z0-9+/]{43}=$", var.encryption_key))
    error_message = "encryption_key must be 32 bytes in base64. Create it with: openssl rand -base64 32"
  }
}

variable "encryption_key_revision" {
  description = "Raise this number only to replace the encryption key on purpose. Until then, another encryption_key has no effect on a Secret that exists."
  type        = number
  default     = 1
  nullable    = false

  validation {
    condition     = var.encryption_key_revision >= 1 && floor(var.encryption_key_revision) == var.encryption_key_revision
    error_message = "encryption_key_revision must be a whole number from 1."
  }
}

# -- Installation ----------------------------------------------------------------

variable "namespace" {
  description = "Namespace of Plotgres. It must exist: the module neither creates nor deletes it."
  type        = string
  default     = "plotgres"
  nullable    = false
}

variable "plotgres_version" {
  description = "Version of Plotgres and its chart. The default is the version that this module was released with."
  type        = string
  default     = "0.10.0" # x-release-please-version
  nullable    = false

  validation {
    condition     = can(regex("^[0-9]+\\.[0-9]+\\.[0-9]+(-[0-9A-Za-z.-]+)?$", var.plotgres_version))
    error_message = "plotgres_version must be an exact version without a v, such as 1.2.3."
  }
}

variable "chart" {
  description = "Address of the Helm chart. Change it to use a copy in your own registry, or a folder."
  type        = string
  default     = "oci://ghcr.io/sealos/charts/plotgres"
  nullable    = false
}

variable "values" {
  description = "Further values of the Helm chart, as in its values.yaml. They are stored in the state, so do not put secrets here."
  type        = any
  default     = {}
  nullable    = false

  validation {
    condition     = can(keys(var.values))
    error_message = "values must be an object, such as { replicaCount = 2 }. For a file, use yamldecode(file(\"values.yaml\"))."
  }
  validation {
    condition     = !can(var.values.database) && !can(var.values.encryptionKey)
    error_message = "Set the database and the encryption key with the inputs of the module, not in values, which are stored in the state."
  }
  validation {
    condition     = !can(var.values.settings.publicUrl)
    error_message = "Set the address with public_url, which would replace settings.publicUrl in values."
  }
  validation {
    condition     = try(length(var.values.previousEncryptionKeys.values), 0) == 0
    error_message = "Put previous encryption keys into a Secret, and its name into previousEncryptionKeys.existingSecret.name. values are stored in the state."
  }
}
