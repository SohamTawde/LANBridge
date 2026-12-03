# Codex model workflow

- Use GPT-6.2 Sol on Medium for routine coding and tests. Suggest High only when a specific blocker needs deeper reasoning. Name the blocker before suggesting a switch.
- Use the project-local `astra_reviewer` only when the user explicitly asks for a second opinion on a specific diff or design decision. Pass the scoped diff or design context to the reviewer. It reviews the supplied material without editing or running commands.
- The reviewer defaults to GPT-6.2 Astra on Low. Suggest Medium only when the decision could affect multiple packages or cause a rewrite.
