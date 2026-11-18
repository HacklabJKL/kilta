output "server_ipv4" {
  description = "Point every hostname's A record here."
  value       = upcloud_server.kilta.network_interface[0].ip_address
}

# README.md says which GitHub environment variable or secret each of these
# goes in.

# Pinned under a fixed name rather than the IP address, which changes when
# the server is replaced. The Deploy workflow connects with
# HostKeyAlias=kilta-server and looks the address up from UpCloud.
output "deploy_known_hosts" {
  value = "kilta-server ${trimspace(tls_private_key.host.public_key_openssh)}"
}

output "deploy_ssh_private_key" {
  value     = tls_private_key.deploy.private_key_openssh
  sensitive = true
}

output "s3_endpoint" {
  value = local.object_storage_endpoint
}

output "s3_bucket" {
  value = upcloud_managed_object_storage_bucket.litestream.name
}

output "aws_region" {
  value = var.object_storage_region
}

output "aws_access_key_id" {
  value = upcloud_managed_object_storage_user_access_key.kilta.access_key_id
}

output "aws_secret_access_key" {
  value     = upcloud_managed_object_storage_user_access_key.kilta.secret_access_key
  sensitive = true
}
