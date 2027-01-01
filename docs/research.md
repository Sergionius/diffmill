# Research and decision history

Observations from public descriptions and README, not source audits or reliability tests. Check licenses before reusing code. For now we are borrowing ideas only.

## Where did we start?

- [qscr/orca-workflow-view](https://github.com/qscr/orca-workflow-view): YAML, Professional cards, visual graph, brief to the live coordinator. Interesting separate plan review, on_reject, gates, stepping phases, fallback and limits. Diffmill has Go, not a new LLM query.
- [Alexander-64/orca-pipeline](https://github.com/Alexander-64/orca-pipeline): The closest in claimed capabilities - YAML, CLI, separate supervisor, Orca, dependencies, remote machines, revision and fallback. CLI is not a unique advantage. To high costs, compare run outside Orca, Pi support, fall behavior and carrying Ralphex on a real-world task.
- Catalogue [Orca](https://orca.dev/plugins?q=agent+workflow): [Pipeline](https://orca.dev/plugins/augustovicente/orca-pipeline), [PI Workflow Status](https://orca.dev/plugins/dom8509/pi-workflow-status), [Model Router](https://orca.dev/plugins/novarave/orca-model-router). Do not build another dashboard without a useful engine.

## Practices for learning

- [Atlas ADE](https://github.com/The-Anthropocene/atlas-ade): deterministic control, separate worktree, independent reviewer of another model, escalation of repeated failures.
- [Hive](https://github.com/ivankuznetsov/hive): Sequence from Inbox and Brainstorm to PR and Finalize, visibility of file artifacts; estimate the price of extra agents.
- [pi-subagents](https://github.com/tintinweb/pi-subagents) and [pi-subagentura](https://github.com/lmn451/pi-subagentura): isolation, surveillance and management from Pi. [CC Workflow Studio](https://github.com/breaking-brake/cc-wf-studio): Visual editing later, if justified.
- [Ralphex](https://github.com/umputun/ralphex), [Superpowers](https://github.com/obra/superpowers), [BMAD](https://github.com/bmad-code-org/BMAD-METHOD), [Agent Orchestrator](https://github.com/OrchestratorInc/agent-orchestrator): Plan execution, independent checks, specialization, fleet management. Do not confuse upstream Ralphex with extensions Sergionius/pi-toolkit.

## Factories and competition

[Claude Dynamic Workflows](https://claude.com/changelog/claude-code-dynamic-workflows) Generates decomposition and parallel work scenarios. [Managed Agents](https://claude.com/changelog/managed-agents-multiagent-outcomes) Delegates to specialists and evaluates by heading. [Grok Build](https://docs.grok.com/build/agents-window/cloud-agent/automations) Offers automation of PR, [self-hosted machines](https://docs.grok.com/build/agents-window/cloud-agent/self-hosted/my-machines). [Shipmill](https://github.com/shipmill/shipmill) Focused on GitHub from issue to delivery and rollback; [Patchmill](https://github.com/rochecompaan/patchmill) It is also positioned as an agent factory.

Hypothesis: Basic orchestration of subagents will become built-in. The value of Diffmill is the same verifiable acceptance conditions over different CLIs, local project validations, independent review, replay control, transparent cost and recovery. If an existing tool is simpler and more reliable for the same scenarios, do not duplicate its functions for the sake of quantity.

## Naming and distribution

Selected Diffmill – Producing Verified Changes (Diff + Mill). Alternatives: general flow, AWT/AWE by analogy with CDT, ORQ (intersection with Orq.ai), Stepdeck (semi-trailer), Baton, Relay, Conductor, Runbook and others. Agent Workflows and Agent Pipeline are lost in the catalog. Brand independent, for Orca – Diffmill – Software Factory, for Pi – /diffmill. Preliminary search for the exact name was not trademark verification or a guarantee of Homebrew availability. Repeat the check before release, including similarities with Shipmill/Patchmill. Packages not published.
