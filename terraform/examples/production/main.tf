# Plotgres at https://plotgres.example.com: two pods, an ingress with TLS, and
# Secrets that Terraform never reads. Create these in the namespace first:
#   - the Secret plotgres with DATABASE_URL and PLOTGRES_ENCRYPTION_KEY
#   - the TLS Secret plotgres-tls with the certificate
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

  public_url = "https://plotgres.example.com"

  # It exists already, with the Secrets.
  namespace             = "plotgres"
  create_namespace      = false
  database_url_secret   = { name = "plotgres" }
  encryption_key_secret = { name = "plotgres" }

  values = {
    replicaCount = 2

    settings = {
      trustedProxies = ["10.244.0.0/16"] # The addresses of the ingress pods.
    }

    ingress = {
      enabled   = true
      className = "nginx"
      annotations = {
        # Long queries and exports.
        "nginx.ingress.kubernetes.io/proxy-read-timeout" = "3600"
      }
      hosts = ["plotgres.example.com"]
      tls = [{
        secretName = "plotgres-tls"
        hosts      = ["plotgres.example.com"]
      }]
    }

    podDisruptionBudget = { enabled = true }
    topologySpreadConstraints = [{
      maxSkew           = 1
      topologyKey       = "kubernetes.io/hostname"
      whenUnsatisfiable = "ScheduleAnyway"
    }]

    networkPolicy = {
      enabled = true
      ingressFrom = [{
        namespaceSelector = {
          matchLabels = { "kubernetes.io/metadata.name" = "ingress-nginx" }
        }
      }]
    }
  }
}

output "setup_token_command" {
  description = "Command that prints the token to create the administrator."
  value       = module.plotgres.setup_token_command
}
