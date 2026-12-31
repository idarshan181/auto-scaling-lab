# Walkthrough: check I understand it

Answer these without looking at the code. Then check against the code and the running demo.

1. Start from a fresh `make up` with the default settings and hold the slider at 1 req/s. At how many instances does the pool settle, and why does it neither grow nor shrink from there?
2. Load stays high and `app-3` needs 40 s to pass its health check. The cooldown is only 10 s and a tick runs every 2 s. What does each tick do during those 40 s, and what is the earliest moment the autoscaler can start creating `app-4`?
3. Scale-in has two triggers: average below 20 %, or the load fits in one fewer instance. With the default settings, does the first trigger ever remove an instance that the second one would have kept? Then raise `SCALE_IN_THRESHOLD` to 70 and set Min to 1: does your answer change, and what can the pool do under a constant load?
