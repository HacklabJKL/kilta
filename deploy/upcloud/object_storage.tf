# The Managed Object Storage service is made by hand during bootstrap, since
# this configuration's own state lives in it. Importing it lets the rest of
# the configuration read its endpoint, and prevent_destroy keeps a careless
# change from taking the state and the backups with it.
import {
  to = upcloud_managed_object_storage.kilta
  id = var.object_storage_service_uuid
}

resource "upcloud_managed_object_storage" "kilta" {
  name              = "kilta"
  region            = var.object_storage_region
  configured_status = "started"

  network {
    family = "IPv4"
    name   = "public"
    type   = "public"
  }

  lifecycle {
    prevent_destroy = true
  }
}

locals {
  object_storage_endpoint = one([
    for e in upcloud_managed_object_storage.kilta.endpoint : "https://${e.domain_name}" if e.type == "public"
  ])
}

# Litestream streams every database here; see deploy/start.sh. This is the
# only copy of the data off the server's disk.
resource "upcloud_managed_object_storage_bucket" "litestream" {
  service_uuid = upcloud_managed_object_storage.kilta.id
  name         = "kilta-litestream"

  lifecycle {
    prevent_destroy = true
  }
}

# The app's own user, which can reach that bucket and nothing else.
resource "upcloud_managed_object_storage_user" "kilta" {
  service_uuid = upcloud_managed_object_storage.kilta.id
  username     = "kilta"
}

resource "upcloud_managed_object_storage_policy" "litestream" {
  service_uuid = upcloud_managed_object_storage.kilta.id
  name         = "kilta-litestream"
  description  = "Read and write the kilta-litestream bucket"
  document = urlencode(jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect = "Allow"
      Action = [
        "s3:GetBucketLocation",
        "s3:ListBucket",
        "s3:GetObject",
        "s3:PutObject",
        "s3:DeleteObject",
      ]
      Resource = [
        "arn:aws:s3:::${upcloud_managed_object_storage_bucket.litestream.name}",
        "arn:aws:s3:::${upcloud_managed_object_storage_bucket.litestream.name}/*",
      ]
    }]
  }))
}

resource "upcloud_managed_object_storage_user_policy" "kilta_litestream" {
  service_uuid = upcloud_managed_object_storage.kilta.id
  username     = upcloud_managed_object_storage_user.kilta.username
  name         = upcloud_managed_object_storage_policy.litestream.name
}

resource "upcloud_managed_object_storage_user_access_key" "kilta" {
  service_uuid = upcloud_managed_object_storage.kilta.id
  username     = upcloud_managed_object_storage_user.kilta.username
  status       = "Active"
}
