# Set in kilta.auto.tfvars -------------------------------------------------

variable "hostnames" {
  description = "Public hostnames Kilta answers on. The first is the server's hostname. Point each one's DNS at the server_ipv4 output."
  type        = list(string)

  validation {
    condition     = length(var.hostnames) > 0
    error_message = "Give at least one hostname."
  }
}

variable "admin_ssh_keys" {
  description = "Public keys that may log in as `admin`, who has sudo."
  type        = list(string)

  validation {
    condition     = length(var.admin_ssh_keys) > 0
    error_message = "Give at least one admin key, or nobody can log in to fix anything."
  }
}

variable "zone" {
  description = "UpCloud zone for the server and its data disk."
  type        = string
  default     = "fi-hel2"
}

variable "plan" {
  description = "Server plan; see `upctl server plans`."
  type        = string
  default     = "1xCPU-1GB"
}

variable "os_disk_size" {
  description = "Size in GB of the system disk. It holds Docker images, not data."
  type        = number
  default     = 25
}

variable "data_disk_size" {
  description = "Size in GB of the disk that holds the SQLite databases."
  type        = number
  default     = 10
}

variable "object_storage_region" {
  description = "Managed Object Storage region; see `upctl object-storage regions`."
  type        = string
  default     = "europe-1"
}

variable "state_bucket" {
  description = "Bucket that holds this configuration's state."
  type        = string
  default     = "kilta-tofu-state"
}

# Set in the environment (TF_VAR_...) -------------------------------------

variable "object_storage_service_uuid" {
  description = "UUID of the Managed Object Storage service made during bootstrap."
  type        = string
}

variable "state_endpoint" {
  description = "https:// URL of the Managed Object Storage service's public endpoint."
  type        = string
}

variable "state_passphrase" {
  description = "Encrypts the state. Losing it means losing the state."
  type        = string
  sensitive   = true
}
