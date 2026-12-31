# Security policy

## Reporting a vulnerability

Report it privately: [open a security advisory](https://github.com/aafeher/gopura/security/advisories/new). Please do not use public issues.

Include the version, what an attacker can achieve, and the steps to reproduce it.

| Step                               | Target         |
| ---------------------------------- | -------------- |
| First answer                       | 3 working days |
| Assessment                         | 7 days         |
| Fix for critical and high severity | 30 days        |

You will be credited in the advisory unless you prefer otherwise. Good faith research on your own installation is welcome.

## Supported versions

Until 1.0 only the latest release gets security fixes. A fix for the built-in Keycloak or PostgreSQL is shipped as a Gopura release.

## Verifying a release

Release tags and container images are signed. `setup.sh` checks the images, and `update.sh` checks both. See [operations](docs/operations.md#images-of-a-release).

- **Images:** signed by the release workflow of this repository, without a key that somebody could lose. With [Cosign](https://docs.sigstore.dev/cosign/system_config/installation/):

  ```sh
  cosign verify ghcr.io/aafeher/gopura:X.Y.Z \
    --certificate-oidc-issuer https://token.actions.githubusercontent.com \
    --certificate-identity https://github.com/aafeher/gopura/.github/workflows/release.yml@refs/tags/vX.Y.Z
  ```

- **Content and origin:** `docker buildx imagetools inspect ghcr.io/aafeher/gopura:X.Y.Z --format '{{ json .SBOM }}'` lists what is in an image, `{{ json .Provenance }}` tells how it was built. The signature covers both.
- **Tag:** signed by the maintainer. The keys are in [`deploy/release-signers`](deploy/release-signers): the command below must print the same version. It accepts no other kind of signature, because Git would trust every PGP key that you have.

  ```sh
  git -c gpg.ssh.allowedSignersFile=deploy/release-signers -c gpg.program=false -c gpg.openpgp.program=false \
    -c gpg.x509.program=false verify-tag --format='%(tag)' vX.Y.Z
  ```

The security design is described in [docs/security.md](docs/security.md).
