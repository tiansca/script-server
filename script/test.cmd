@echo off
chcp 65001 >nul 2>&1  :: 设置编码为UTF-8，避免日志中文乱码

:: 1. 切换到指定工作目录（/d 参数支持跨盘符切换，必加）
cd /d D:\share\app\java-demo

:: 1. 创建logs目录（Windows中md等价于Linux的mkdir，已存在时不会报错）
md logs 2>nul

:: 2. 后台运行Java Jar包并输出日志
:: 关键说明：
:: - start /b：后台运行程序（替代Linux的nohup + &）
:: - 路径分隔符：Windows用\而非Linux的/
:: - 2>&1：和Linux一致，将错误输出重定向到标准输出
:: - 请务必修改下面的日志路径为你Windows的实际路径（比如D:\www\java-demo\logs\app.log）
start /b java -jar target\demo-0.0.1-SNAPSHOT.jar > D:\share\app\java-demo\logs\app.log 2>&1

echo 程序已后台启动，日志文件路径：D:\www\java-demo\logs\app.log
:: pause >nul  :: 可选：保留窗口，按任意键关闭（删除此行则运行后直接关闭窗口）