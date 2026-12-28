package ent

//go:generate go run -mod=mod entgo.io/ent/cmd/ent generate --feature sql/versioned-migration ./schema --template=file=./schema/templates/has_id.tmpl --template=file=./schema/templates/create_bulk.tmpl --template=file=./schema/templates/garage_document_immutable.tmpl --template=file=./schema/templates/update_contracts.tmpl --template=file=./schema/templates/traversal_select.tmpl
