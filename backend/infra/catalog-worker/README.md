# Worker seccomp profile

`seccomp.json` starts from [Moby’s default profile](https://github.com/moby/profiles/blob/a0fa70805f742f7da15b367770d802ea2a86c68b/seccomp/default.json), commit `a0fa70805f742f7da15b367770d802ea2a86c68b`. The original file’s SHA-256 is `3320527d4568265ac97a077609b1bfd4cfd0d789eeb9239b7e094b1526675406`. `LICENSE` contains its Apache-2.0 license.

The only rule change adds `SCMP_ACT_ALLOW` for `clone`, `setns` and `unshare`, which Chrome needs to create its sandbox namespaces without `CAP_SYS_ADMIN`. This allows more namespace operations than Docker’s default policy, but keeps its other syscall rules and Chrome’s sandbox. It does not enable privileged mode or disable AppArmor.

Use the root `catalog-worker.compose.yaml` with Docker Compose, not Docker Stack. Compose reads this profile during container creation; it is not a container bind mount. No host-wide Docker setting is needed. The host must permit unprivileged user namespaces. Re-run the local runtime check after changing the profile or worker image, and test on the target host before live work.
