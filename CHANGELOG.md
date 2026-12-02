# Changelog

All notable changes to this provider are documented in this file.

## 1.1.0 (2026-12-02)

### Features

- ACME certificates:
  - `pbs_acme_account`: register ACME accounts (Let's Encrypt or any ACME
    directory, optional External Account Binding); contact updates in place.
    Registrations that the ACME server rejects because of a malformed account
    key from PBS ("invalid EC public key") are retried with a new key.
  - `pbs_acme_plugin`: DNS challenge plugins (`data` as a sensitive map).
  - `pbs_acme_node_config`: the node's ACME account and up to 5 domains.
  - `pbs_acme_certificate`: order the proxy certificate; `triggers` re-order on
    changes, destroy reverts to a self-signed certificate.
  - Data sources: `pbs_acme_account`, `pbs_acme_accounts`, `pbs_acme_plugin`,
    `pbs_acme_plugins`, `pbs_acme_directories`.
- Test environment: Pebble ACME test server in `docker-compose.yml`
  (`PBS_TEST_ACME_DIRECTORY`).

### Dependencies

- `terraform-plugin-log` 0.11.0, `terraform-plugin-docs` 0.25.0.
- `testify` 1.12.1 (tests only).
- GitHub Actions moved to their current major versions and are pinned to
  commit SHAs.

## 1.0.2 (2026-11-27)

### Features

- Access control:
  - `pbs_user`: PBS users (comment, name, email, enable, expire, password for
    the `pbs` realm; password changes via `/access/password`).
  - `pbs_api_token`: API tokens; the secret is exposed once as sensitive
    `value`, and changing `regenerate_trigger` rotates it while keeping the
    token's ACLs.
  - `pbs_acl`: single ACL entries (path, user or token, role, `propagate`).
  - Data sources `pbs_user`, `pbs_users`, `pbs_acls` and `pbs_roles`.

### Bug fixes

- Requests no longer fail when PBS cannot acquire a config lock in time
  (`Unable to acquire lock ... Interrupted system call`), e.g. while another
  task or a parallel apply holds it: the provider retries with backoff.
- Failed PBS tasks now report PBS's error message instead of only an exit code,
  and tasks that finish with warnings are no longer treated as failures.
- Datastore creation no longer stacks two retry loops, which could block other
  datastore operations for minutes.
- Waiting for a PBS task stops when the operation is cancelled instead of
  sleeping until the timeout.

## 1.0.1 (2026-11-27)

First release of the maintained fork of
[mcfitz2/terraform-provider-pbs](https://github.com/mcfitz2/terraform-provider-pbs),
published as `laurinstreng/pbs`. Switch existing configurations with
`terraform state replace-provider registry.terraform.io/mcfitz2/pbs registry.terraform.io/laurinstreng/pbs`.

This release starts the 1.x line of the fork. It still contains one breaking
change (webhook `secret`, see below) because the previous form never worked
against PBS; from here on, breaking changes only happen in major releases.

### Features

- `pbs_sync_job`: local datastore-to-datastore sync jobs (omit `remote`);
  switching between local and remote is an in-place update; `push` requires
  a `remote` and is validated at plan time.
- `digest` is now populated on datastores, remotes and jobs (informational;
  it is not used for optimistic locking).

### Bug fixes

- All resources: objects deleted outside Terraform are removed from state and
  re-created instead of failing every plan.
- Clearing optional attributes (comments, notification fields, S3 endpoint
  options, matcher targets, metrics comment) now removes them on the server.
- No more perpetual diffs for values PBS omits at their default (datastore
  `disabled`, notification `disable`/`mode`/`port`, metrics defaults).
- `pbs_metrics_server`: import works (`<type>/<name>`); the `server`/`port`
  style no longer causes diffs.
- Remote data sources (`pbs_remote_stores`, `pbs_remote_namespaces`,
  `pbs_remote_groups`) work again; store names are no longer empty and
  datastores in maintenance mode no longer break the scan.
- `pbs_webhook_notification`: headers and body are sent in the format PBS
  expects.
- `pbs_sync_job`: rate/burst values such as `10MiB` no longer cause
  inconsistent results.
- Documentation: correct API token format `user@realm!tokenname:secret`.

### Breaking changes

- `pbs_webhook_notification`: `secret` is now a sensitive map of named secrets
  instead of a single string. PBS stores webhook secrets as named values that
  are referenced in the `body` and `headers` templates as
  `{{ secrets.<name> }}`; the previous string form was rejected by PBS
  ("Expected array - got scalar value") and never worked. Migration:
  replace `secret = "x"` with `secret = { name = "x" }` and reference it as
  `{{ secrets.name }}`. Secret values are never returned by PBS, so they cannot
  be imported; changes to secret names made outside Terraform are detected as
  drift.
- `pbs_notification_endpoint` data source: the always-empty `secret` attribute
  was replaced by `secret_names`, the list of secret names configured on a
  webhook endpoint (values are never exposed).
