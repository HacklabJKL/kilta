# Kilta on UpCloud

Kilta runs on one small UpCloud server: Docker runs the image built from the
repository's Dockerfile, and Caddy in front of it gets the TLS certificates.
The SQLite databases live on a separate data disk, and Litestream streams
every change to a bucket in UpCloud Managed Object Storage, as
`deploy/start.sh` describes.

The server and its disk are in Warsaw (`pl-waw1`); the object storage is in
the `europe-1` region, which is based in Helsinki. Both are in the EEA.

OpenTofu describes all of it in this directory. Two workflows drive it:

- **Infrastructure** (`.github/workflows/infra.yml`) checks this directory
  on pull requests and runs `tofu apply` when a change to it reaches `main`.
- **Deploy** (`.github/workflows/deploy.yml`) runs after CI passes on
  `main`: it builds the image, copies it to the server over SSH, sends the
  app's configuration, and starts it. On the server the deploy key can only
  run `server/kilta-deploy`.

## What can be lost, and what cannot

| Thing | Where | If it goes |
|---|---|---|
| Databases | data disk `kilta-data`, plus the `kilta-litestream` bucket | Both have `prevent_destroy`, so OpenTofu refuses to delete them. |
| Server | `upcloud_server.kilta` | Rebuilt from this directory. **Its IPv4 address changes**, so DNS has to follow; CI finds the new address by itself. |
| App configuration | GitHub Actions secrets and variables | Sent again on every deploy. |
| OpenTofu state | `kilta-tofu-state` bucket, encrypted | Without `STATE_PASSPHRASE` it cannot be read. Keep the passphrase in a password manager too. |

Changing `server/cloud-init.yaml`, a file it installs, or `admin_ssh_keys`
replaces the server. The plan says `must be replaced` when that happens.

## UpCloud's free trial

The account this was first set up on is on UpCloud's trial, which shaped two
choices:

- **Zone.** The trial creates nothing in either Helsinki zone, and since
  November 2026 nothing in Stavanger (`no-svg1`) either, where Kilta first
  ran. `kilta.auto.tfvars` sets `pl-waw1`. Changing the zone means a new data
  disk, and `prevent_destroy` stops OpenTofu from simply replacing the old
  one. To move, with the server stopped or gone, copy the disk to the new
  zone, swap the copy into the state, and apply:

  ```bash
  upctl storage clone kilta-data --title kilta-data --zone <zone> --tier maxiops
  tofu state rm upcloud_storage.data
  tofu import upcloud_storage.data <UUID of the copy>
  ```

  Then change `zone`, push, and delete the old disk by hand once Kilta is up
  in the new zone. Without a copy, the new server starts on an empty disk and
  restores from the bucket instead.
- **Firewall.** The trial refuses servers without UpCloud's firewall, so
  `server.tf` turns it on. There are no `upcloud_firewall_rules`, so it
  filters nothing itself.

## First-time setup

All of this is done once, by someone logged in to UpCloud with `upctl`.

### 1. Object storage, by hand

OpenTofu keeps its state in this service, so the service has to exist before
OpenTofu can run. After that, OpenTofu imports the service and manages it
like everything else.

```bash
upctl object-storage create --name kilta --region europe-1 --network type=public,name=public,family=IPv4 --wait
upctl object-storage bucket create kilta --name kilta-tofu-state
upctl object-storage user create kilta --username tofu
upctl object-storage user policy attach kilta --username tofu --policy ECSS3FullAccess
upctl object-storage access-key create kilta --username tofu
upctl object-storage show kilta
```

`access-key create` shows the secret only once, so save it right away. `show`
gives the service UUID and its public endpoint.

### 2. Local credentials

Create `deploy/upcloud/.env`. Git ignores it.

```bash
export AWS_ACCESS_KEY_ID=...                  # the tofu user's key from step 1
export AWS_SECRET_ACCESS_KEY=...
export TF_VAR_state_endpoint=https://...      # the public endpoint from step 1
export TF_VAR_object_storage_service_uuid=... # the service UUID from step 1
export TF_VAR_state_passphrase=...            # make one: openssl rand -base64 32
```

Also keep the passphrase in a password manager: the state cannot be read
without it.

The UpCloud provider uses the token that `upctl account login` stored in your
keyring. Alternatively, export `UPCLOUD_TOKEN`.

### 3. Hostnames and admin keys

Fill in `kilta.auto.tfvars`.

### 4. First apply, locally

```bash
cd deploy/upcloud
source .env
tofu init
tofu plan
tofu apply
```

Point each hostname's DNS A record at `tofu output -raw server_ipv4`. Keep
the TTL short, around 300 seconds, since a replaced server gets a new
address. The server has no IPv6 address, so there is no AAAA record. Caddy
keeps retrying until DNS resolves, then gets its certificates.

### 5. Move existing data

Skip this if there is nothing to keep. Otherwise do it **before** the first
deploy: on an empty disk and an empty bucket, Kilta would start with empty
databases.

1. Stop changes on the old host, so nothing is written after the copy.
2. Copy everything under `kilta/` in the old Litestream bucket to `kilta/` in
   `kilta-litestream`. Any S3 tool works, such as `rclone copy` or
   `aws s3 sync` with `--endpoint-url`. Use the old bucket's credentials to
   read, and the `tofu` user's credentials from step 1 to write.

On its first start, the server restores the databases from there.

### 6. GitHub Actions secrets and variables

Both workflows read them from the `kilta-prod` environment. Its deployment
branch rule allows only `main`, so a workflow edited on another branch cannot
read them. Keep that rule. To approve each run by hand, add required
reviewers to the environment.

From `deploy/upcloud`, after the first apply:

```bash
# Infrastructure workflow
gh secret set --env kilta-prod UPCLOUD_TOKEN                     # see below
gh secret set --env kilta-prod STATE_ACCESS_KEY_ID --body "$AWS_ACCESS_KEY_ID"
gh secret set --env kilta-prod STATE_SECRET_ACCESS_KEY --body "$AWS_SECRET_ACCESS_KEY"
gh secret set --env kilta-prod STATE_PASSPHRASE --body "$TF_VAR_state_passphrase"
gh variable set --env kilta-prod STATE_ENDPOINT --body "$TF_VAR_state_endpoint"
gh variable set --env kilta-prod OBJECT_STORAGE_SERVICE_UUID --body "$TF_VAR_object_storage_service_uuid"

# Deploy workflow: reaching the server. It looks the address up from UpCloud
# with UPCLOUD_TOKEN, and pins the host key under the name kilta-server.
gh variable set --env kilta-prod DEPLOY_KNOWN_HOSTS --body "$(tofu output -raw deploy_known_hosts)"
tofu output -raw deploy_ssh_private_key | gh secret set --env kilta-prod DEPLOY_SSH_KEY

# Deploy workflow: Litestream
gh variable set --env kilta-prod S3_ENDPOINT --body "$(tofu output -raw s3_endpoint)"
gh variable set --env kilta-prod S3_BUCKET --body "$(tofu output -raw s3_bucket)"
gh variable set --env kilta-prod AWS_REGION --body "$(tofu output -raw aws_region)"
gh variable set --env kilta-prod LITESTREAM_ACCESS_KEY_ID --body "$(tofu output -raw aws_access_key_id)"
tofu output -raw aws_secret_access_key | gh secret set --env kilta-prod LITESTREAM_SECRET_ACCESS_KEY

# Deploy workflow: Kilta itself. If moving from another host, reuse its values
openssl rand -base64 48 | gh secret set --env kilta-prod KILTA_SESSION_SECRET  # a new secret signs everyone out once
gh secret set --env kilta-prod KILTA_OIDC_CLIENT_SECRET
gh variable set --env kilta-prod KILTA_LAB_SLUG --body ...
gh variable set --env kilta-prod KILTA_LAB_NAME --body ...
gh variable set --env kilta-prod KILTA_LAB_HOSTS --body ...      # space-separated
gh variable set --env kilta-prod KILTA_OIDC_ISSUER --body ...
gh variable set --env kilta-prod KILTA_OIDC_CLIENT_ID --body ...
# Optional: KILTA_LAB_LANG, KILTA_OIDC_API_CLIENTS, KILTA_DOOR_ROLES
# Optional, for account administration: KILTA_DIRECTORY_CLIENT_ID and the
# KILTA_DIRECTORY_CLIENT_SECRET secret, then KILTA_DIRECTORY_MEMBER_GROUPS,
# _BOARD_GROUPS, _ADMIN_ROLES and _INVITE_LIFESPAN to change the defaults.
# Those roles, clients and groups only seed a new lab: after its first boot
# they are changed on Kilta's Settings page, and a deploy leaves them be.
```

`deploy/start.sh` explains each `KILTA_*` setting. A variable left empty is
not sent at all. To keep a setting as it is, leave it empty; there is no way
to send an empty value.

For `UPCLOUD_TOKEN`, make a token for CI rather than reusing your own login.
GitHub's runners have no fixed addresses, so the token has to accept every
IP. The UpCloud web console can make one. So can `upctl`, if your own login
token was created with permission to create tokens:

```bash
upctl account token create --name kilta-ci --expires-in 8760h --allow-ip-range 0.0.0.0/0 --allow-ip-range ::/0
```

Either way, give it a long expiry and put renewing it in the calendar.

### 7. Sign-in

Register the new hostnames' redirect URIs on the `kilta` client in Keycloak.
`kilta lab signin` prints the URIs a hostname needs.

If you copied existing data over in step 5, the lab already exists, and
`KILTA_LAB_HOSTS` only applies when a lab is first created. Kilta has no
command for adding a hostname to an existing lab yet. Until it has one, an
admin can add it on the server once Kilta is running:

```bash
sudo docker exec kilta sqlite3 /data/kilta.db \
  "INSERT INTO lab_host (host, lab_id) SELECT 'kilta.example.org', id FROM lab WHERE slug = 'jyvaskyla'"
```

Kilta looks the host up on each request, so no restart is needed.

### 8. First deploy

Run the Deploy workflow from the Actions tab, or push to `main`.

## Day to day

- **Deploying:** merge to `main`. If the new version does not come up, the
  workflow fails and prints its last log lines. The site stays down until
  you roll back or deploy a fix.
- **Rolling back:** `ssh admin@<host> sudo kilta-deploy "up <older sha>"`.
  The server keeps the previous image for this. Older images can be
  deployed again from GitHub by re-running that commit's Deploy run.
- **Logs:** `ssh admin@<host> journalctl -u kilta -f`.
- **Changing the server:** edit this directory in a pull request, and run
  `tofu plan` locally to see what will happen. The Infrastructure workflow
  applies it on merge without asking. A replaced server comes up empty, and
  the workflow then starts a Deploy.

## Handing over to a Hacklab-owned account

1. In the new account, repeat steps 1–4.
2. Copy the `kilta-litestream` bucket across, as in step 5.
3. Update the GitHub secrets and variables from step 6.
4. Repoint DNS.
5. Delete the old account's server, disk and service. They have
   `prevent_destroy`, so remove it in a local copy, then run `tofu destroy`
   with the old account's credentials and state.
