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

:: GCI -- Darkstar 264.000 AM for Cold War Germany (operator 2026-12-29, off the
:: Cold War VFR Pack kneeboard: DARKSTAR 1 E-3A, Hornet COMM1 CH2 / COMM2 CH3).
:: Same role as start_gci_caucasus.bat - read the notes there. The pack's E-2C
:: Wizard 1 (265.000, mission 01) feeds this same picture; it has no net of its
:: own. Terrain masks the radar (pkg/terrain germany grid, 2026-12-29).
start "vSFG-7 GCI Darkstar (Germany)" cmd /c "%~dp0atc.exe --gci-only --map germany --airfield ETAR --gci-callsign Darkstar --gci-freq 264.0 --gci-picture-interval 10m --radio-story=true --srs-addr %SRS% --tacview-addr %TACVIEW% --eam-password %EAM% --log-level %LOG%"
