# Companies Module

Quick reference for company storage layout, frontend endpoints, and protobuf usage.

## Storage

Companies are stored in the storage bucket under prefix directories:

* **Company Metadata**: `companies/<companyId>/company.pb` (serialized `CompanyProtoRow`)
* **Transactions**: `companies/<companyId>/transactions.pb`
* **Accounts**: `companies/<companyId>/accounts.pb`

---

## Endpoints

HTTP interface exposed to the frontend:

* `GET /api/companies` - List all companies
* `POST /api/companies` - Create a new company
* `GET /api/companies/{id}` - Retrieve a company by ID
* `PUT /api/companies/{id}` - Update company details
* `DELETE /api/companies/{id}` - Delete a company (Currently not implemented / returns `501`)

---

## Protobuffers

Defined in [companies.proto](file:///home/kristofer.tingdahl@canonical.com/Development/kvittoburken.se/server/companies/companies.proto):

* **CompanyProtoRow**: Represents the metadata of a single company. Saved directly to `company.pb` in storage.
* **CompaniesProto**: A collection/wrapper of company rows. Not stored in the database; used only to wrap lists in a single protobuf payload when communicating with the frontend.
