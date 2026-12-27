# Container image signing and provenance

The current release workflow uses GitHub Actions OIDC-backed build provenance
attestations for the verified platform image digests and published manifest.
It does not use a Cosign private key, does not need a stored signing password,
and must not read private signing material from this checkout.

The historical `backend/cosign.pub` is retained only for verifying historical
signatures. The corresponding encrypted private-key file was removed from the
current tree. Removing a file does not erase its earlier copies from Git
history; do not reuse that key for new signing. If it was configured outside
this repository, the operator should revoke or rotate it there, update the
verification trust policy, and provision any replacement private key and
password exclusively through the release environment's managed secret store.
Do not silently change the trust policy for deployed consumers or commit a
replacement key to Git.

The existing OCI attestation workflow remains unchanged. No new repository
secret is required and no signed release operation is disabled by this cleanup.
