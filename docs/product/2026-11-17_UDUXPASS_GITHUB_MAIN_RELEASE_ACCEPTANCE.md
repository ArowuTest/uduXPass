# uduXPass GitHub `main` release integration and acceptance

**Prepared:** 17 November 2026
**Decision:** HOLD — no production/main publish pending security and external integration gates

## Canonical source and isolation

- GitHub: `ArowuTest/uduXPass`, current `main` at `fa67040ab88d38572fafbfd02e02857479ab8d1d`.
- The original VibeTide-related clone `C:\Users\sanus\VibeTide\uduxpass-seed` is on its own dirty VibeTide development branch. Do not change or clean it.
- The already-tested uduXPass hardening source is a **distinct worktree** within that Git clone: `feat/uduxpass-production-hardening-20261115`, at `dc0d25981d865d651760356cc4d7c12e612738ab`.
- Independently cloned **standalone** `C:\Users\sanus\Projects\uduxpass-release-review-20261117` has its own `.git` directory. Its local `main` remains `fa67040`; its `release/uduxpass-hardening-20261117` branch cleanly fast-forwards through 22 source commits to `dc0d259`, covering 190 files. No VibeTide-specific changed files or deployment config were included in those original 22 commits.
- **Publishing safety:** this standalone clone was created from local source, and its `origin` currently points to the original local checkout, **not** the GitHub remote. Do **not** use `git push origin main` from this review clone. The hardening worktree has the correct GitHub remote. GitHub pushes require the FS Remote host's separate affirmative approval.
- No remote GitHub branch, PR, `main` merge, Render deploy or Vercel production deploy has been performed for these changes.

## Immutable architecture and migrations

The user-required Entity → Repository → Use Case → UnitOfWork → PostgreSQL adapter pattern, existing domain enums, and source/feature boundaries are preserved.

Forward-only migrations added on the hardening branch: `066`–`082` inclusive (17 migrations). This includes Scanner device/lease/manifest proof and revoked-identity fencing, commercial beneficiary ownership, refunded funds custody, large event operations, verified recipient delivery and audit. Existing migrations are not rewritten.

## Isolated release-source verification evidence

- Go 1.25.12 `go vet ./...`, `go build ./...`, and complete short test suite with race detector `go test -p=1 ./... -short -race`: **PASS**.
- Dedicated isolated PostgreSQL17 lab `uduxpass_release_review_20261117`, WSL `B8PG17Labs`, port `55731`: `go test -p=1 -tags=integration ./cmd ./internal/usecases/payments ./internal/interfaces/http/handlers -run PG17`: **PASS**. Includes strict migration replay, Scanner proof, payments/refunds, beneficiary segregation, recipient retry, atomic event publication, assigned seating (including 200,000 seats), reporting and Admin creation routes.
- Scanner PWA `npm ci`, 33/33 Vitest, `npm run check`, production Vite/esbuild build: **PASS**. Known large JS chunk warning remains, not a build failure.
- Customer web baseline `npm ci`, TypeScript check, ESLint, Next.js production build, five focused checkout Playwright tests and client bundle secret scan: **PASS**, with one pre-existing unused ESLint-disable warning. These are not full hosted 4-app E2E proofs.

## Supply-chain remediation isolated in this release review

The original web lockfile failed `npm audit --audit-level=high` with **1 critical, 18 high and 8 moderate** issues. A targeted release-only dependency update replaces vulnerable Next.js `16.2.12` with the available patched `16.4.6` and brings Axios, Zod and transitive dependencies forward. It updates pinned `sharp`, `brace-expansion` and `minimatch`. Matching `eslint-config-next 16.2.12` and `eslint-plugin-react-hooks 7.0.1` retain the existing codebase's known lint rules after newer plugins caused 24 unrelated React-effect/purity errors. No production source or lint-rule suppression was applied to solve those errors. The dependency candidate is **not approved for release** until its reproducible `npm ci`, production build, browser tests and audits pass. See checkpoint for latest evidence.

**Remaining external advisory:** `picomatch` advisory `GHSA-fc5q-39xc-vjpf` is reported as affecting all available versions. The full GitHub CI `npm audit --audit-level=high` currently reports high-severity **dev/build-tool** exposures in both web (14 high) and Scanner (6 high). `npm audit --omit=dev --audit-level=high` has passed **with zero vulnerabilities** for both applications. Do **not** silently weaken the existing full CI audit or apply `npm audit fix --force` (which proposes breaking Vite/Next downgrades); obtain a scoped security acceptance decision or a patched dependency upstream first. Until then, a GitHub PR is expected to have a failing full-audit gate.

## Auto-deployment and release controls

- GitHub `main` push runs `.github/workflows/ci.yml` and, after success, `.github/workflows/deploy.yml`. Render's `render.yaml` currently declares `branch: main` and `autoDeploy: true`, which can start **before** CI finishes. Render supports the safer `autoDeployTrigger: checksPass` setting; confirm/set it in the live service before the merge, and check whether a GitHub deploy hook would then duplicate Render deployments. The live dashboard configuration has not yet been independently inspected.
- Vercel customer web and Scanner PWA are connected to GitHub. Preview and production build settings must be checked, including the two public Scanner signing pins `VITE_SCANNER_OFFLINE_ED25519_PUBLIC_KEY_B64` and `VITE_SCANNER_TICKET_RS256_SPKI_SHA256` derived from the actual backend signing keys using `backend/cmd/scannertrust`. Missing/mismatched pins intentionally prohibit offline physical admission; never expose private seeds in Vite/CI.
- Before a production release: prove signed-in purchaser vs attendee QR isolation, Customer → Organizer → Admin → Scanner joined journey, two disconnected Scanner devices/revocation and clock-tampering negatives, multiworker failure recovery, real SMTP delivery, Paystack/MoMo finality, performance/load and migration-operator credentials. Refund initiation stays off by default pending external acceptance.

## Controlled GitHub integration

1. Preserve both original `main` and the VibeTide dirty checkout; review the complete 22+ commit diff and the separately validated dependency patch.
2. After local review, publish a **feature/release branch** to `ArowuTest/uduXPass` with the host-governed Git push approval. Never force-push or push directly to `main`.
3. Open a GitHub PR targeting `main`; run full GitHub CI, static security scans, PostgreSQL compatibility, hosted preview and independent acceptance. Document and resolve the `picomatch` advisory explicitly; do not declare red CI green.
4. Verify live Render `checksPass` gating, deployment deduplication, exact database migration credentials and Scanner build public signing anchors **before merging**.
5. Merge to `main` with explicit owner approval. Observe existing Render/Vercel deployments and their exact Git SHAs. Run signed-in smoke tests, reconcile business outcomes and keep a documented rollback plan.

**Current decision:** GitHub `main` remains unchanged. Local release work alone is not permission to automatically deploy.


## Final isolated dependency-patch gates (17 November 2026)

The tested *release-review* dependency correction modifies only `uduxpass-web/package.json` and `uduxpass-web/package-lock.json` alongside this release report. It uses patched Next.js **16.4.6**, compatible `eslint-config-next` **16.2.12**, and preserves the original React Hooks lint plugin **7.0.1** rather than introducing breaking lint-policy behaviour. Targeted npm-safe updates and dependency overrides upgrade vulnerable runtime libraries without changing customer or admin UI code, domain enums or server architecture.

**From a clean reproducible `npm ci`:** TypeScript **PASS**; ESLint **PASS** with one pre-existing unused-disable warning; patched Next.js production build **PASS**; checkout Playwright **5/5 PASS**; browser-bundle secret scan **PASS**; web **production-only** `npm audit --omit=dev --audit-level=high` **0 vulnerabilities**. Scanner Vitest **33/33**, TypeScript, Vite production build and browser-bundle secret scan **PASS**; Scanner production-only npm audit **0 vulnerabilities**.

**Do not imply a green full CI security audit.** Current GitHub CI intentionally runs the **full** `npm audit --audit-level=high`, which remains RED for an upstream `picomatch` ReDoS advisory reported against all available versions and propagated through development/build tools. Affected advisory is `GHSA-fc5q-39xc-vjpf`. Web had **14 high** and Scanner **6 high** findings attributable to this dependency family in the most recent full-audit runs. A scoped, evidence-based security exception would need explicit approval and independent review; failing full-audit checks must not be silently suppressed. The supplied release branch is therefore for **review**, not yet for automatic GitHub `main` production deployment.

GitHub `main` and hosted Render/Vercel services are unchanged. A host-governed GitHub push/PR is a **separate later action** and is not made merely by committing local release files.
