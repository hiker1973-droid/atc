@echo off
cd /d C:\SkyeyeATC
if not defined SKYEYE_SRS (
    echo ERROR: SKYEYE_SRS env var not set. Run: setx SKYEYE_SRS ^<host:port^>  then open a new cmd.
    pause
    exit /b 1
)
set SRS=%SKYEYE_SRS%
if not defined SKYEYE_TACVIEW (
    echo ERROR: SKYEYE_TACVIEW env var not set. Run: setx SKYEYE_TACVIEW ^<host:port^>  then open a new cmd.
    pause
    exit /b 1
)
set TACVIEW=%SKYEYE_TACVIEW%
if not defined SRS_EAM (
    echo ERROR: SRS_EAM env var not set. Run: setx SRS_EAM ^<password^>  then open a new cmd.
    pause
    exit /b 1
)
set EAM=%SRS_EAM%
set LOG=info
set GOMAXPROCS=2
set GOGC=50
set GOMEMLIMIT=256MiB

:: GCI -- Overlord 266.000 AM (Foothold; operator 2026-10-21). Same role as
:: start_gci_caucasus.bat (Darkstar on Day and Night); read the notes there.
:: Started by start_region_syria.bat since 2026-10-21 (skyeye.exe is off Foothold).
start "vSFG-7 GCI Overlord (Syria)" cmd /c "%~dp0atc.exe --gci-only --map syria --airfield LCRA --gci-callsign Overlord --gci-freq 266.0 --gci-picture-interval 10m --srs-addr %SRS% --tacview-addr %TACVIEW% --eam-password %EAM% --log-level %LOG%"
