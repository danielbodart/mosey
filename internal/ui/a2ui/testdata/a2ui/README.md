# A2UI v1.0 JSON schemas (test data)

These files are A2UI's own JSON schemas, version 1.0. Tests use them to
check mosey's A2UI lines (`docs/spec/ui.md` §5.4, §16). No production
code reads them, and no binary contains them.

- Source: <https://github.com/a2ui-project/a2ui>, directory
  `specification/v1_0/json`.
- Commit: `aaf3b14ece0688a1818bd968cf2991ed85899d8e` (2026-12-04). Spike
  S13 read the repository at the same commit
  (`docs/spikes/s13-a2ui/FINDINGS.md`).
- Copyright Google LLC.
- Licence: Apache License 2.0. mosey is Apache-2.0 too (PLAN D2), so this
  directory needs no second licence text.
- A2UI has no `NOTICE` file at that commit.

The files are copied unchanged. Do not edit them. To update them, copy
the whole directory from a new commit, and change the commit here and in
`DEPENDENCIES.md`.

SHA-256 of each file:

```
6a4282dfb26af95a73d960572a31b91c5d5c89d1f9e54cbb8d24c599afcbc3a2  agent_capabilities.json
2f575f783fdda0e4d175fe5d331661655e4a4901613262322792dae7e823761d  agent_to_renderer.json
3d3fef882fe5cc22932d3a91713defaeeb329126200954c06bf9f2c56df51c56  agent_to_renderer_list.json
e306af2521e731db673415115d55b3d0e66453945c071e34298b4cb1dff88014  agent_to_renderer_list_wrapper.json
836a48b2deb7ae76c3b68cb4e79c2faa24cba36d4d5396474894796797364d44  catalog_definition.json
c4e78305be1de73eecb37f8179ba169730250611703683af291b18135a6430dc  common_types.json
3ebd2889764d892df16d034643ecd9e3a3fc02f298fa05577b95d9e287e703de  renderer_capabilities.json
16f7d6a9aa31fed6fd3a1deb924db14a759ff6514bfe386a0dca8c48389cdbc8  renderer_data_model.json
58ecde02101f0f37566b5e238dc6ef6af628c3ff312fce0e17ab7670b7215465  renderer_to_agent.json
98899d7d16222207af3bfd9aab12aa7b8f68dc8b5267dcf76d867236235ec5d8  renderer_to_agent_list.json
a0dbcaf2340def4485c287c19888aa81041ddee75e5717129457d4a39fbcc593  renderer_to_agent_list_wrapper.json
7df58a955dfcd5241bfd5631df8fd291eb02d66f2f9a12304d5395517d64202f  sample.json
```
