# Git workflow

| Branch | Fungsi |
|---|---|
| `master` | Rilis. Setiap rilis diberi tag `vX.Y.Z`. CI men-deploy ke Render dari branch ini. |
| `qa` | Pengujian sebelum rilis. |
| `dev` | Integrasi fitur. |
| `feature/<nama>` | Satu fitur, dibuat dari `dev`. |

Alur:

```
git switch dev
git switch -c feature/<nama>
# ... commit ...
git switch dev
git merge --no-ff feature/<nama> -m "Merge branch 'feature/<nama>' into dev"

# promosi rilis
git switch qa
git merge --no-ff dev -m "Merge branch 'dev' into qa"
git switch master
git merge --no-ff qa -m "Merge branch 'qa' into master: release vX.Y.Z"
git tag -a vX.Y.Z -m "Release vX.Y.Z"
```

Pesan commit memakai Conventional Commits, satu baris, dalam bahasa Inggris, contoh:
`feat(auth): add refresh token rotation`.
