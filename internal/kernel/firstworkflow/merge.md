<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
Merge the change through the forge adapter with the merge message given, which ends with the attestation trailers, passing the head commit that the merge decision approved, so that the forge refuses the merge if the head moved. Do not merge any other commit. Then write the decision given as the note of the merge commit in `refs/notes/form31`, and push that ref. Report the merge commit and its trailers.
