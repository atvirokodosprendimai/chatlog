# Fixtures

Each case is a pair: `<case>.in.json` goes through one pure function, and the result must equal `<case>.out.json`.

- `translate/`: an opencode hook call -> the chatlog event and the Claude-shaped hook JSON that `chatlog hook EVENT`
  reads on stdin. `api` names the plugin API: `v2` (opencode 2.x, `default {id, setup}`; the `arg` objects are
  captured from opencode 2.1.4 on 2026-12-12 by a plugin that logged every hook it got), `v1` (opencode 1.x named
  hooks; the shapes are from `@opencode-ai/plugin` 1.19.4 `dist/index.d.ts` and the SDK's event types, not captured:
  no 1.x binary was at hand).
- `answer/`: what `chatlog hook EVENT` printed (sampled from chatlog at 4a65dc48 on a scratch store with test hook
  notes; the deny with a transcript the server covers) -> the effect: context, deny, log. Two cases are cut from
  sampled output, not printed as such: `truncated` (session-start's answer cut in half) and `error-line` (a line of
  chatlog's hooks.log, standing for anything printed on stdout that is not the answer).
- `apply/`: an effect and the opencode hook's argument -> the argument as the plugin leaves it, or the error it throws.
