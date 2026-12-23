# Firebase Hosting Setup – Command Log

A step-by-step record of commands to set up Firebase Hosting for the Flutter web frontend.

---

## 1. Prerequisites

```bash
# Verify Firebase CLI is installed
firebase --version
# If not installed:
npm install -g firebase-tools

# Login to Firebase
firebase login

# Verify project access
firebase projects:list
# ✔ ledgerguard-c7557
```

---

## 2. Initialize Firebase Hosting

```bash
# Navigate to Flutter app directory
cd frontend/app

# Option A: Manual setup (what we did)
# Created .firebaserc manually:
cat > .firebaserc << 'EOF'
{
  "projects": {
    "default": "ledgerguard-c7557"
  }
}
EOF

# Added hosting section to firebase.json manually
# (see firebase.json — hosting.public = "build/web", SPA rewrites)

# Option B: Interactive setup (alternative)
firebase init hosting
# Select: ledgerguard-c7557
# Public directory: build/web
# Single-page app: Yes
# GitHub Actions: No (we set up manually)
```

---

## 3. Build Flutter Web

```bash
cd frontend/app

# Development build
flutter build web

# Staging build (uses EnvConfig.staging → Cloud Run API)
flutter build web --release -t lib/main_staging.dart

# Production build (uses EnvConfig.prod → https://api.ledgerspear.com)
flutter build web --release -t lib/main_prod.dart

# Output: build/web/
# Verify:
ls build/web/index.html
grep '<title>' build/web/index.html
# <title>LedgerGuard</title>
```

---

## 4. Deploy Manually (first time)

```bash
cd frontend/app

# Preview before deploying
firebase hosting:channel:deploy preview
# Creates a temporary preview URL

# Deploy to production
firebase deploy --only hosting
# ✔ Deploy complete!
# Hosting URL: https://ledgerguard-c7557.web.app
#          or: https://ledgerguard-c7557.firebaseapp.com
```

---

## 5. Set Up GitHub Actions Secret

```bash
# Generate a service account for CI/CD deployment
# Go to: https://console.firebase.google.com/project/ledgerguard-c7557/settings/serviceaccounts

# Option A: Use Firebase CLI to generate token (deprecated but simpler)
firebase login:ci
# Copy the token → GitHub repo → Settings → Secrets → FIREBASE_TOKEN

# Option B: Use service account (recommended)
# 1. Go to Google Cloud Console → IAM → Service Accounts
# 2. Create service account: github-actions-firebase
# 3. Grant role: Firebase Hosting Admin
# 4. Create JSON key
# 5. Add to GitHub: Settings → Secrets → FIREBASE_SERVICE_ACCOUNT
#    (paste the entire JSON key content)
```

---

## 6. Custom Domain (optional, future)

```bash
# Add custom domain in Firebase Console
# Firebase Console → Hosting → Custom domains → Add custom domain

# Or via CLI:
firebase hosting:sites:list
# Then configure DNS:
# A record: @ → Firebase IPs
# CNAME: www → ledgerguard-c7557.web.app

# Firebase auto-provisions SSL certificate
```

---

## 7. Useful Commands

```bash
# Check deployment history
firebase hosting:channel:list

# Rollback to previous version
firebase hosting:clone SOURCE_SITE_ID:SOURCE_CHANNEL TARGET_SITE_ID:live

# View hosting config
firebase hosting:sites:list

# Delete preview channels
firebase hosting:channel:delete CHANNEL_ID
```

---

## Architecture

```
Developer → git push main
    ↓
GitHub Actions (deploy.yml)
    ↓
flutter build web --release -t lib/main_staging.dart   (staging)
flutter build web --release -t lib/main_prod.dart      (production — future)
    ↓
firebase deploy --only hosting
    ↓
Firebase Hosting CDN (global)
    ↓
Users access: https://ledgerguard-c7557.web.app
    ↓
Flutter app calls:
  Staging → https://ledgerspear-api-ineifpjrdq-uc.a.run.app (GCP Cloud Run)
  Production → https://api.ledgerspear.com (Hetzner backend — future)

## Manual Deploy (Staging)

```bash
cd frontend/app
flutter build web --release -t lib/main_staging.dart
firebase deploy --only hosting
# Hosting URL: https://ledgerguard-c7557.web.app
# API target: https://ledgerspear-api-ineifpjrdq-uc.a.run.app
```
```

## 2026-12-23 — the auto-deploy workflow was pointed at the wrong app

Found while checking CI on a backend commit: the `Deploy` workflow has failed on **every**
push to main for at least six commits. Two faults, one hiding the other.

1. `flutter-version: '3.24.0'`, whose Dart SDK is below the `^3.10.7` both Flutter apps
   require → `version solving failed` at `flutter pub get`. `ci.yml` had moved to 3.38.7;
   `deploy.yml` had not.
2. Behind that, `working-directory: frontend/app` and `entryPoint: frontend/app` — the
   **stale Bloc app**, not `frontend-flutter/`. It also built `lib/main_staging.dart` with no
   `--dart-define=API_BASE_URL`, so the API URL would have fallen back to its compile-time
   default.

Had fault 1 not existed, every merge to main would have published the wrong application to
app.ledgerspear.com. The broken SDK pin is the only reason production was not overwritten.

**Fixed** in `fix/frontend-deploy-targets-live-app`: `frontend-flutter`, Flutter 3.38.7 (same
as ci.yml), `--dart-define=API_BASE_URL=https://api.ledgerspear.com`.

Verified locally — the exact build command the workflow runs:
```
cd frontend-flutter && flutter build web --release --dart-define=API_BASE_URL=https://api.ledgerspear.com
✓ Built build/web
```

**Merging this re-arms automatic production deploys on every push to main**, which have been
dormant for the whole period above. That is the workflow's intent, but it is a live change.

> The other red job, `Deploy to Hetzner` → `Error: missing server host`, is the backend and is
> expected while the box is down.
