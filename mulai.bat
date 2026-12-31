@echo off
rem Klik dua kali untuk membuka EngCoach. Tutup jendela ini untuk mematikannya.
cd /d "%~dp0"
docker info >nul 2>&1 || start "" "%LOCALAPPDATA%\Programs\DockerDesktop\Docker Desktop.exe"
echo Menunggu Docker...
:tunggu
docker start engcoach_db >nul 2>&1
docker exec engcoach_db pg_isready -q >nul 2>&1 || (ping -n 4 127.0.0.1 >nul & goto tunggu)
start "" cmd /c "ping -n 9 127.0.0.1 >nul & start http://localhost:8090/practice"
go run ./cmd/server
pause
