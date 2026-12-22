output "namespace" {
  description = "Namespace of Plotgres. It is known once Plotgres is installed."
  value       = helm_release.plotgres.namespace
}

output "setup_token_command" {
  description = "Command that prints the token to create the administrator. Once there is a user, it prints nothing or an old token that no longer works."
  value       = "kubectl --namespace ${helm_release.plotgres.namespace} logs --selector app.kubernetes.io/instance=plotgres --container plotgres --tail=-1 | grep setup_token | sort | tail -n 1"
}
