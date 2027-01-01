# Git publication

Two project flags independent of auto_save_plan, both false by default. auto_push requires auto_commit. After persisting an accepted decision, commit only the reviewed tree with normal git commit hooks, without including task text. Push by SHA only to the upstream, without force. Store delivery results separately from the Reviewer decision. Do not replay side effects on resume. Test a local bare remote, a vetoing hook, index changes and a rejected push.
