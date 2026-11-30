-- Revierte la migración 000007 (recuperación de contraseña).
--
-- OJO: borra la tabla `recuperacion_password` con TODOS sus códigos
-- (los códigos son de un solo uso y expiran en 1 hora, así que no hay
-- datos que valga la pena conservar).
--   sudo -u postgres psql -d donavida -f 000007_recuperacion_password.down.sql

DROP TABLE IF EXISTS recuperacion_password;
