-- +goose Up
-- Legacy attachment credentials have no information identifying the issuing
-- session. Revoke only these credentials so no unbound bearer survives the
-- upgrade. Existing interactive sessions can refresh to obtain a new pair.
DELETE FROM auth_tokens
WHERE id IN (
    SELECT auth_tokens_roles FROM auth_roles WHERE role = 'attachments'
);

-- +goose Down
-- Revoked credentials cannot safely be restored.
SELECT 1;
