# One small server runs Kilta in Docker behind Caddy, which gets the TLS
# certificates. The server holds nothing that cannot be rebuilt: the
# databases live on a separate disk that outlives it, and Litestream copies
# them to object storage as well.
#
# Changing anything in cloud-init.yaml, the files it installs or the admin
# keys REPLACES the server. The data disk carries over, but the public IPv4
# address changes, so DNS has to follow (see the server_ipv4 output). The
# infrastructure workflow redeploys Kilta afterwards.

# Generated here rather than on the server so that a replacement server has
# the same host key and CI's known_hosts keeps working.
resource "tls_private_key" "host" {
  algorithm = "ED25519"
}

# The key CI deploys with. It can only run kilta-deploy (see server/).
resource "tls_private_key" "deploy" {
  algorithm = "ED25519"
}

resource "upcloud_storage" "data" {
  title = "kilta-data"
  zone  = var.zone
  size  = var.data_disk_size

  lifecycle {
    prevent_destroy = true
  }
}

resource "upcloud_server" "kilta" {
  hostname = var.hostnames[0]
  title    = "kilta"
  zone     = var.zone
  plan     = var.plan
  metadata = true

  # Trial accounts refuse servers without UpCloud's firewall. With no
  # upcloud_firewall_rules it filters nothing itself; only Caddy (80, 443)
  # and SSH listen publicly anyway.
  firewall = true

  template {
    storage = "Debian GNU/Linux 13 (Trixie)"
    size    = var.os_disk_size
    title   = "kilta-system"
  }

  # Attached second, so it is /dev/vdb; kilta-prepare-disk relies on that.
  storage_devices {
    storage = upcloud_storage.data.id
    address = "virtio"
    type    = "disk"
  }

  network_interface {
    type = "public"
  }

  login {
    keys              = var.admin_ssh_keys
    create_password   = false
    password_delivery = "none"
  }

  user_data = templatefile("${path.module}/server/cloud-init.yaml", {
    hostnames          = var.hostnames
    admin_ssh_keys     = var.admin_ssh_keys
    host_private_key   = tls_private_key.host.private_key_openssh
    host_public_key    = trimspace(tls_private_key.host.public_key_openssh)
    deploy_public_key  = trimspace(tls_private_key.deploy.public_key_openssh)
    kilta_deploy       = file("${path.module}/server/kilta-deploy")
    kilta_prepare_disk = file("${path.module}/server/kilta-prepare-disk")
    kilta_service      = file("${path.module}/server/kilta.service")
  })
}
