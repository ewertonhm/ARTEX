# Node tarballs for the hardened Docker image

`docker-build.ps1` / `docker-build.sh` download the official Node.js binary
tarball here and verify it against the SHA-256 published at:

https://nodejs.org/dist/v22.22.0/SHASUMS256.txt

The `Dockerfile` copies this directory and checks the checksum again before
extracting. Do not commit the `.tar.xz` files.

Do **not** put these under `vendor/` — Go treats that path as module vendoring.
