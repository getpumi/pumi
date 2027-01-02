<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. Tests (ARB-017)

- [x] 1.1 In `internal/kernel/arbitration_test.go`, add to `TestARulingThatIsNotAWinForTheWorkFromOtherMakers` the case of a ruling for the work with a failing point. It passes from the start, because the kernel already does this; the requirement's text is what changes.

## 2. Checks

- [x] 2.1 Run `make test`.
