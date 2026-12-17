@echo off
rem Rebuild the pilot records site and upload it to Cloudflare Pages (behind the Discord sign-in in functions\).
rem Needs the one-time setup in README.md. Run from anywhere.
setlocal
set "SITE=C:\Users\afhin\OneDrive\Desktop\SKYEYE ATC Dev\Pilot Site Preview"
set "PROJECT=vmfa225-pilots"
cd /d "%~dp0"
python -I -B ..\site_build.py all || exit /b 1
call npx wrangler pages deploy "%SITE%" --project-name %PROJECT% --branch main --commit-dirty=true || exit /b 1
