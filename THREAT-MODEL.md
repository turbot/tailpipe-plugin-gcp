# Threat model

This file says what the GCP plugin for Tailpipe protects, who can reach it from outside, and which control stands at each
boundary. A security review checks the code against it; when the code and this file disagree, one of them is wrong and
the change that fixes it updates both.

The plugin runs on the user's own machine, as the user, inside Tailpipe's collection process. It has no server, no
listening port and no state of its own beyond a temp dir per collection.

## Assets

- **The user's GCP credentials and access tokens.** A service account key file or its inline contents, an
  `impersonate_access_token`, the identity named in `impersonate_service_account`, and the tokens minted from them.
- **The user's local files and Tailpipe data.** Anything the user's account can write: their home directory, their
  Tailpipe install and the collected tables.

## Who can reach the code from outside

The plugin's own configuration is the user's, so the user is trusted. Two groups of other people can put data in front of
the plugin:

- **Anyone who can write objects to a bucket the user collects from** (`gcp_storage_bucket` source). They choose
  the object names and the contents of each object.
- **Anyone whose activity produces audit records** that the user collects, from a bucket or from the Cloud Logging API
  (`gcp_audit_log_api` source). They choose, to the extent GCP lets them, the text in fields such as the principal,
  the resource name and the request.

## Boundaries and controls

Each row is a place where data from outside reaches something the user owns. The *Control* column is what the code does
or is meant to do. Where the code does not yet do it, the row says so and names the open issue.

### 1. Connection credentials to the GCP clients

`config/gcp_connection.go`.

- **Threat:** a credential or token is written to a log, an error or a table, where someone else can read it.
- **Control:** credentials are read only from the user's own connection config (a file path, inline contents, or the
  `impersonate_*` fields) or, when none is set, from Google's Application Default Credentials on the user's machine.
  They are handed straight to the Google client options. They are never logged: the plugin's
  log lines name the bucket and layout, not the connection, and a failed read reports the path, not the contents.
  A change that logs, prints or stores a value from `GcpConnection` breaks this control.
- **Note:** a credentials value that looks like a path is read from disk, and `~` is expanded. It comes from the user's
  config, so it is the user's own choice of file, not outside input.

### 2. Bucket object names to local temp paths

`sources/storage_bucket`.

- **Threat:** an object named with `..` segments (or an absolute path) is written outside the collection temp dir,
  over a file the user owns.
- **Control:** the path a download is written to must stay inside the collection temp dir, whatever the object is named.
- **Gap:** the download path is built from the object name with `path.Join`, which resolves `..` rather than refusing it,
  so this control does not hold yet. Tracked in #176.

### 3. Bucket JSON and API log records to the mapper

`tables/audit_log/audit_log_mapper.go`.

- **Threat:** a record with a field of an unexpected type crashes the collection (a panic), so one bad record stops the
  whole run, or lets an attacker hide activity by making collection fail.
- **Control:** the mapper decodes into typed structs, returns an error for input it does not understand (an unsupported
  source type, a payload that is not valid JSON). It must never panic on a record from outside, whatever type a field
  has.
- **Gap:** the third-party principal map is read with an unchecked type assertion, so a value that is not a string
  panics. Tracked in #177.

### 4. The Cloud Logging filter

`sources/audit_log_api`.

- **Threat:** text from outside reaches the filter sent to the Logging API and changes which entries are read.
- **Control:** the filter is built only from the user's config (the project, which may also come from the
  `CLOUDSDK_CORE_PROJECT` or `GCP_PROJECT` environment variable, and the collection time range) and a fixed list of log
  types. A `log_types` value must be one of `activity`, `data_access`, `system_event` or `policy`: config
  validation rejects any other, and the filter step ignores an unknown value. No text from a log record or a bucket is
  put in the filter.
- **Note:** the project id is put in the filter as it is written in the user's config, not escaped. It is the user's own
  value, not outside input, so it does not cross the boundary, but it is not a place to pass anything an outside party
  controls.

## Out of scope

- The Tailpipe core and the plugin SDK, including how a collection temp dir is made and how the file layout
  pattern is matched to object names. A fix there is the SDK's; this plugin stays responsible for what it does with a
  name once it has it (boundary 2).
- What a GCP project owner can do inside GCP: who can write to a bucket, who can read audit logs. The plugin reads with
  the permissions the user's credentials already have.
- The user's own configuration. A user who points the plugin at a file or a project is making their own choice.

## Keeping this file true

A change that adds a source, reads a new kind of outside data, writes to disk from outside input, or logs something
from the connection updates this file in the same PR. Each *Gap* is removed when the issue it names closes, and the
control's text is then the whole row.
