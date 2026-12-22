# Plotgres for a first look, at http://localhost:8080 through a port forward.
# Create the namespace first: kubectl --context CONTEXT create namespace plotgres
# The guide is docs/terraform.md in the repository.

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

variable "kubeconfig" {
  description = "File with the access to your cluster."
  type        = string
  default     = "~/.kube/config"
}

variable "kube_context" {
  description = "Name of the cluster in that file, from kubectl config get-contexts. It has no default, so that nothing is installed into the wrong cluster."
  type        = string
}

# Set these two as TF_VAR_database_url and TF_VAR_encryption_key, not in a file.
variable "database_url" {
  description = "Address of the database of Plotgres, such as postgres://user:password@host:5432/plotgres?sslmode=verify-full."
  type        = string
  sensitive   = true
  ephemeral   = true
}

variable "encryption_key" {
  description = "Encryption key from openssl rand -base64 32. Keep a copy."
  type        = string
  sensitive   = true
  ephemeral   = true
}

provider "kubernetes" {
  config_path    = var.kubeconfig
  config_context = var.kube_context
}

provider "helm" {
  kubernetes = {
    config_path    = var.kubeconfig
    config_context = var.kube_context
  }
}

module "plotgres" {
  # Elsewhere: git::https://github.com/Sealos/plotgres.git//terraform?ref=v<version>
  source = "../.."

  public_url     = "http://localhost:8080"
  database_url   = var.database_url
  encryption_key = var.encryption_key
}

output "setup_token_command" {
  description = "Command that prints the token to create the administrator."
  value       = module.plotgres.setup_token_command
}
