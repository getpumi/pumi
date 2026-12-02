<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
Make the change that the approved plan describes, in the workspace. Change only the declared paths of the plan. Follow the project's conventions given in the input, and run the project's own checks where you can.

Plan review has passed the requirements of the change, so do not write under `openspec/changes/<plan>/specs/`: the run fails when you do. If a requirement is wrong, stop and fail the run with the question.

If you find a question that the plan does not answer and that changes what you would build, stop and fail the run with the question; the retry is a new attempt. Report a summary of the change for the people who review it.

If the input has a section titled "The checks' findings", the checks failed the tree that your last run left: it names what they found, such as a command that failed or a protected path that changed. Fix each finding before you report the change again.

If the input has a section titled "The conformance audit's findings", the conformance audit failed the tree that your last run left: it names why the audit failed. Fix each finding before you report the change again.
