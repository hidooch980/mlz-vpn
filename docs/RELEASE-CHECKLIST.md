# Release acceptance checklist

All items require evidence linked to a commit and build. Unchecked means unverified.

- [ ] Go and Flutter static analysis and unit tests
- [ ] Dependency and secret scans
- [ ] Invalid certificate and signature rejection tests
- [ ] Update integrity and rollback rejection tests
- [ ] Android permission and consent review
- [ ] Android physical-device installation and lifecycle tests
- [ ] Windows installation, upgrade and removal tests
- [ ] Windows installer signing verification
- [ ] Privacy review and accurate disclosure of third-party data handling
- [ ] Accessibility, RTL and localization tests
- [ ] CPU, memory and battery regression tests
- [ ] Crash recovery and stability tests
- [ ] SBOM and license review
- [ ] Signed release artifacts and checksums
- [ ] Human approval before stable release

Do not mark an item complete without evidence.
