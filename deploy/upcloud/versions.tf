terraform {
  required_version = ">= 1.9"

  required_providers {
    upcloud = {
      source  = "UpCloudLtd/upcloud"
      version = "~> 5.49"
    }
    tls = {
      source  = "hashicorp/tls"
      version = "~> 4.1"
    }
  }

  # The state lives in a bucket on the same Managed Object Storage service
  # that holds Kilta's Litestream replicas. README.md describes creating that
  # service and bucket by hand, once, before the first `tofu init`.
  backend "s3" {
    bucket = var.state_bucket
    key    = "kilta/terraform.tfstate"
    region = var.object_storage_region
    endpoints = {
      s3 = var.state_endpoint
    }
    use_path_style              = true
    skip_credentials_validation = true
    skip_region_validation      = true
    skip_requesting_account_id  = true
    skip_metadata_api_check     = true
    skip_s3_checksum            = true
  }

  # The state holds secrets: the server's SSH host key, the deploy key and the
  # Litestream access key. Encrypt it, and saved plans too, with a passphrase
  # kept outside the bucket.
  encryption {
    key_provider "pbkdf2" "passphrase" {
      passphrase = var.state_passphrase
    }
    method "aes_gcm" "default" {
      keys = key_provider.pbkdf2.passphrase
    }
    state {
      method   = method.aes_gcm.default
      enforced = true
    }
    plan {
      method   = method.aes_gcm.default
      enforced = true
    }
  }
}

# Credentials come from UPCLOUD_TOKEN, or locally from the keyring that
# `upctl account login` writes to.
provider "upcloud" {}
