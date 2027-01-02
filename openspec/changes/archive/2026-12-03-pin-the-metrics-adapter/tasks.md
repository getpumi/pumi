<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. The own level's test

- [x] 1.1 Change the test of MTR-010's own-level scenario in `cmd/pumi/metrics_test.go` to read the thresholds of `.pumi/pumi.txtpb` and check a pass at them and a denial one over each of them.
- [x] 1.2 Add a test that the thresholds of `.pumi/pumi.txtpb` with the first workflow need the `metrics` program the file names (MTR-005).

## For a person

- [x] 2.1 Pin getpumi/adapter-lizard in `.pumi/pumi.txtpb` with its reproducible build and SHA-256, and set the thresholds of decision 0398.
