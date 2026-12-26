# Temporary dependency security mitigations

| Advisory | Affected dependency | Mitigation | Removal criteria |
| --- | --- | --- | --- |
| [GHSA-hmmp-q352-cg4j](https://github.com/advisories/GHSA-hmmp-q352-cg4j) (CVE-2026-142247) | Koa 2.16.4, via the optional Tailwind config viewer; upstream advisory identifies versions through 3.3.0, with no fixed version listed as of 2026-12-25. | Explicitly disable the optional viewer in `frontend/nuxt.config.ts`. The Nuxt Tailwind module otherwise enables this HTTP service in development. Production static builds do not require it. `frontend/lib/security-config.test.ts` checks the setting. | Restore the viewer only after an upstream fix is verified, the resolved dependency is no longer affected, and the normal frontend tests pass. |

The application does not use the Tailwind config viewer for its runtime functionality. The dependency may still appear in package audits until upstream provides a corrected version.
