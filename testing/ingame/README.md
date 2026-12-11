# In-game tests

The kit never starts the game. You launch TF2; the kit prepares the game folder before and collects the results after. It needs `gargoyle_radar_3.dem` in `tf/` (the ctf_helltrain_event casual match).

## Runs

For each configuration (`stock`, `tfsweep`, `nohats`), from this folder in PowerShell:

```powershell
.\kit.ps1 setup -Config tfsweep
# launch TF2, open the console:  exec tfd_shots   (the game quits by itself)
.\kit.ps1 collect
# launch TF2 again, console:     exec tfd_bench   (about 5 minutes, quits by itself)
.\kit.ps1 collect
```

When done with all configurations:

```powershell
.\kit.ps1 cleanup
```

Results land in `testing/results/<config>-<time>/`: the console log, six screenshots, and the timedemo line.

## What each run answers

| Check | Where |
|---|---|
| Hidden cosmetics are gone, default headgear shows on the right classes and teams | screenshots |
| No model, checksum or particle errors caused by our files | `tfsweep_shots.log` |
| TF2 loads our single-file VPK from `tf/custom` | the first two together |
| Frame rate and frame time variability against stock and no-hats-bgum | `tfsweep_bench.log` |

Close TF2 before every `kit.ps1` command; the kit refuses to touch files while the game runs.
