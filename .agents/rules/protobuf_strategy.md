# Protobuf & Storage Schema Evolution Strategy

This document defines the guidelines and rules for evolving Protobuf schemas, document storage naming, and version compatibility across the codebase.

---

## 1. File & Storage Naming (Major Versioning)
- **Protobuf Schemas**: Named with explicit major version (e.g., `accounting.v1.proto`, `files.v1.proto`, `banking.v1.proto`, `companies.v1.proto`, `users.v1.proto`).
- **Storage Object Names**: Named with the major version (e.g., `companies/{id}/accounting.v1.pb.br`, `companies/{id}/files.v1.pb.br`, `companies/{id}/company.v1.pb`, `companies/{id}/banking.v1.pb.br`, `users.v1.pb`).
- **Optimistic Concurrency Preserved**: All software instances running on `v1` read and write to the same storage object key with atomic revision checks (`WriteObjectIfRevisionMatch`).

---

## 2. In-Payload Minor Version & Git Commit Tracking
Every root document protobuf message defines standard version header fields:
```protobuf
message AccountingProto {
  int32 schema_minor_version = 1;      // 0 for v1.0, 1 for v1.1, etc.
  string last_modified_by_commit = 2;  // Git commit hash from debug.ReadBuildInfo()
  ...
}
```

- **Atomic, Zero-Overhead**: Versioning metadata is serialized inside the binary `.pb.br` payload in the single write operation. No secondary manifest files (like `version.json`) or S3 tags required.
- **Portability**: Persists across raw downloads, ZIP exports, local development, and cloud-to-cloud migrations.

---

## 3. Compatibility & Guard Rules
1. **Backwards Compatibility**:
   - Tag indices for existing fields are immutable.
   - New fields are added additively with incremented `schema_minor_version`.
2. **A/B Testing & Downgrade Protection**:
   - When a node running `SchemaMinor = X` reads data written by `SchemaMinor = Y`:
     - If `Y <= X`: Permitted to read and write.
     - If `Y > X`: Permitted to read, but **blocked from writing** (`ErrNewerSchemaVersionWriteForbidden`) to prevent clobbering new fields.
3. **Safe Rollbacks**:
   - Rollbacks between releases that share the same `schema_minor_version` (e.g., bug fixes) succeed without any write restrictions.
4. **Breaking Changes**:
   - Handled by introducing a new major version (`*.v2.proto` and `*.v2.pb.br`).
