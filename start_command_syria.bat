@echo off
cd /d C:\SkyeyeATC
if not defined SKYEYE_SRS (
    echo ERROR: SKYEYE_SRS env var not set. Run: setx SKYEYE_SRS ^<host:port^>  then open a new cmd.
    pause
    exit /b 1
)
set SRS=%SKYEYE_SRS%
if not defined SRS_EAM (
    echo ERROR: SRS_EAM env var not set. Run: setx SRS_EAM ^<password^>  then open a new cmd.
    pause
    exit /b 1
)
set EAM=%SRS_EAM%
set LOG=info
:: Boot weather follows the loaded mission. The DCS hook writes current_mission.txt on every
:: load (its setx re-pin of SKYEYE_MIZ can't run: os.execute is a stub in DCS hooks, 2026-11-21).
:: Falls back to SKYEYE_MIZ when the file or the .miz it names is missing.
set "CUR_MIZ="
if exist "%~dp0current_mission.txt" set /p CUR_MIZ=<"%~dp0current_mission.txt"
if defined CUR_MIZ if exist "%CUR_MIZ%" set "SKYEYE_MIZ=%CUR_MIZ%"
set MIZ_FLAG=
if defined SKYEYE_MIZ set MIZ_FLAG=--miz-path "%SKYEYE_MIZ%"
set TACVIEW_FLAG=
if defined SKYEYE_TACVIEW set TACVIEW_FLAG=--tacview-addr "%SKYEYE_TACVIEW%"

echo [vSFG-7] Starting Syria Command (282.0)...
:: --handoff-marshal-freq 306.3: Syria Marshal (Hornet COMM1 CH3 "CVN-72 AI
:: MARSHALL", operator ruling 2026-09-19; was 306.1).
start "vSFG-7 Command (Syria)" cmd /c "%~dp0atc.exe --command-only --command-chatter --map syria --command-gci-name Overlord --command-gci-freq 266.0 --command-freq 282.0 --command-name vSFG-7-Command --command-voice onyx --handoff-marshal-freq 306.3 --srs-addr %SRS% --eam-password %EAM% %TACVIEW_FLAG% %MIZ_FLAG% --pprof-port 7775 --log-level %LOG%"
echo [vSFG-7] Syria Command launched.
