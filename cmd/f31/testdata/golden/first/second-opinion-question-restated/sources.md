<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# second-opinion-question-restated

The second opinion answers the planning run's question and the compare run finds that the answers agree, so the plan goes back to planning. The next planning run lists the same question again. A second opinion already answered it, so questions.open does not count it, the plan goes on to the spec gate, and no second round of the second opinion and the compare run starts (decision 0601).
