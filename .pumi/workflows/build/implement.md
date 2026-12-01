<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
Make the change that the approved plan describes, in the workspace. Change only the declared paths of the plan. Follow the project's conventions given in the input, and run the project's own checks where you can.

Write the tests first. Run them before you write the code that makes them pass, and see them fail because the behavior is missing (decision 0119). Put the command you ran and its failing output in your summary, because the final change cannot show the order.

Plan review has passed the requirements of the change, so do not write under `openspec/changes/<plan>/specs/`: the run fails when you do. If a requirement is wrong, stop and fail the run with the question.

If you find a question that the plan does not answer and that changes what you would build, stop and fail the run with the question; the retry is a new attempt. Report a summary of the change for the people who review it.
