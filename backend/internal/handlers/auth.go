package handlers

import (
	"database/sql"
	"donavida-backend/internal/database"
	"donavida-backend/internal/email"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

// Clave para los tokens JWT (con variables de entorno)
var jwtKey = []byte(getJWTSecret())

func getJWTSecret() string {
	database.LoadDotEnv()
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		secret = os.Getenv("JWT_Secret")
	}
	if secret == "" {
		log.Fatal("Fatal: la variable de entorno JWT_SECRET no esta definida")
	}
	return secret
}

type claims struct {
	Email string `json:"email"`
	RolID int    `json:"rol_id"`
	jwt.RegisteredClaims
}

type usuarioInput struct {
	Nombre        string `json:"nombre"`
	Email         string `json:"email"`
	Correo        string `json:"correo"` // alias que usa la app móvil
	Password      string `json:"password"`
	RolID         int    `json:"rol_id"`
	InstitucionId *int   `json:"institucion_id"`
}

// contrasenaSegura exige mínimo 8 caracteres con al menos una
// mayúscula, una minúscula y un dígito.
func contrasenaSegura(p string) bool {
	if len(p) < 8 {
		return false
	}
	var mayus, minus, digito bool
	for _, c := range p {
		switch {
		case c >= 'A' && c <= 'Z':
			mayus = true
		case c >= 'a' && c <= 'z':
			minus = true
		case c >= '0' && c <= '9':
			digito = true
		}
	}
	return mayus && minus && digito
}

// contieneDigito dice si el texto tiene algún dígito (0-9).
func contieneDigito(s string) bool {
	return strings.ContainsAny(s, "0123456789")
}

// Función Register para atender la ruta /api/register
func Register(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	var input struct {
		Nombre        string `json:"nombre"`
		Email         string `json:"email"`
		Password      string `json:"password"`
		RolID         int    `json:"rol_id"`
		InstitucionId *int   `json:"institucion_id"` // Usamos puntero para manejar nulos si es un admin general
		// Mensaje opcional del admin general para el correo de bienvenida
		// (máx. 500 caracteres; vacío = sin mensaje). El frontend solo
		// muestra este campo al admin general.
		Mensaje string `json:"mensaje"`
	}

	err := json.NewDecoder(r.Body).Decode(&input)
	if err != nil {
		http.Error(w, "Error al leer los datos: "+err.Error(), http.StatusBadRequest)
		return
	}

	// Nombre de usuario sin números (acentos, espacios y guiones sí se
	// permiten). Solo aplica al nombre del usuario, no a otros campos.
	if contieneDigito(input.Nombre) {
		http.Error(w, "El nombre de usuario no puede contener números.", http.StatusBadRequest)
		return
	}

	// Contraseña segura: mínimo 8 caracteres, mayúscula, minúscula y
	// número. Se exige al registrar y también al entrar: un usuario
	// existente con contraseña débil no puede iniciar sesión hasta que
	// un administrador le asigne una contraseña nueva (ver Login).
	if !contrasenaSegura(input.Password) {
		http.Error(w, "La contraseña debe tener al menos 8 caracteres e incluir mayúsculas, minúsculas y números.", http.StatusBadRequest)
		return
	}

	// Encriptar la contraseña con bcrypt
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		http.Error(w, "Error al encriptar la contraseña", http.StatusInternalServerError)
		return
	}

	// Resolver al creador (si viene token JWT): su id queda en creado_por
	// (columna de la migración 000002) y, si es admin_institucion (rol_id 2),
	// la institución del nuevo usuario se fuerza a la suya: no puede crear
	// usuarios para otra institución. Tampoco puede crear un admin general.
	// El personal médico (rol_id 3) NO puede crear usuarios.
	// Sin token (registro público /api/register), creado_por queda NULL.
	creador, tieneCreador := sesionDesdeToken(r)
	if tieneCreador && creador.RolID == 3 {
		http.Error(w, "El personal médico no puede crear usuarios", http.StatusForbidden)
		return
	}
	// Solo un administrador (rol 1 o 2) puede crear usuarios con sesión:
	// los roles de la app móvil tampoco crean usuarios web.
	if tieneCreador && creador.RolID != 1 && creador.RolID != 2 {
		http.Error(w, "Solo un administrador puede crear usuarios", http.StatusForbidden)
		return
	}
	// Los usuarios móviles NO se crean desde la web: nacen en la app
	// (POST /api/auth/register), que es la que pide tipo de sangre y
	// los guarda en `usuarios_moviles`. Si se crearan aquí quedarían en
	// `usuarios` sin fila móvil y la app no podría leer su perfil.
	if idMovil, errRol := resolveRolID(rolUsuarioMovil); errRol == nil && input.RolID == idMovil {
		http.Error(w, "Los usuarios móviles se crean desde la app, no desde la web", http.StatusForbidden)
		return
	}
	// Registro público (sin token): no se pueden crear administradores
	// (ni admin general ni admin de la app móvil). La creación de admins
	// queda solo para el admin general con sesión (ModalRegistrarUsuario).
	if !tieneCreador {
		if input.RolID == 1 {
			http.Error(w, "El registro público no puede crear administradores", http.StatusForbidden)
			return
		}
		if idAdminMovil, errRol := resolveRolID(rolAdminMovil); errRol == nil && input.RolID == idAdminMovil {
			http.Error(w, "El registro público no puede crear administradores", http.StatusForbidden)
			return
		}
	}
	institucionID := input.InstitucionId
	if tieneCreador {
		if creador.RolID == 2 {
			if input.RolID == 1 {
				http.Error(w, "Un admin institucional no puede crear un administrador general", http.StatusForbidden)
				return
			}
			if creador.InstitucionID == nil {
				http.Error(w, "Tu usuario no tiene institución asignada. Pide al administrador general que te asigne una institución.", http.StatusBadRequest)
				return
			}
			v := *creador.InstitucionID
			institucionID = &v
		}
	}
	var creadoPor *int
	if tieneCreador {
		creadoPor = &creador.ID
	}

	// Insertar en la base de datos vinculando la institución correspondiente
	query := `INSERT INTO usuarios (nombre, email, password_hash, rol_id, institucion_id, estado, creado_por) VALUES ($1, $2, $3, $4, $5, true, $6)`
	_, err = database.DB.Exec(query, input.Nombre, input.Email, string(hashedPassword), input.RolID, institucionID, creadoPor)
	if err != nil {
		log.Printf("Error al registrar usuario: %v", err)
		http.Error(w, "Error al registrar el usuario en la BD: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Correo de bienvenida (fire-and-forget, en goroutine): el envío NUNCA
	// debe hacer fallar ni ralentizar el registro; si Resend falla, solo
	// queda en el log del servicio. Solo si el usuario nuevo tiene correo.
	if strings.TrimSpace(input.Email) != "" {
		mensaje := strings.TrimSpace(input.Mensaje)
		if len([]rune(mensaje)) > 500 {
			mensaje = string([]rune(mensaje)[:500])
		}
		go func() {
			if err := email.SendBienvenida(input.Email, input.Nombre, mensaje); err != nil {
				log.Printf("No se pudo enviar el correo de bienvenida a %s: %v", input.Email, err)
			}
		}()
	}

	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]string{"mensaje": "Usuario registrado con éxito"})
}

// Función Login para atender la ruta /api/login
func Login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	var input usuarioInput
	err := json.NewDecoder(r.Body).Decode(&input)
	if err != nil {
		http.Error(w, "Error al leer los datos", http.StatusBadRequest)
		return
	}

	// La app móvil manda "correo"; la web manda "email". Se aceptan los dos.
	if input.Email == "" {
		input.Email = input.Correo
	}

	// 1. Buscar al usuario ÚNICAMENTE por su correo: primero en la
	// tabla web (`usuarios`, incluye admin_movil) y si no está ahí, en
	// la tabla móvil (`usuarios_moviles`). El JWT lleva el rol que se
	// encontró, y la sesión se resuelve después en esa misma tabla.
	var storedHash string
	var nombreUsuario string
	var rolID int
	var rolNombre string
	var activo bool
	var institucionID sql.NullInt64
	var institucionNombre sql.NullString

	query := `SELECT u.nombre, u.password_hash, u.rol_id, COALESCE(r.nombre, ''), u.estado, u.institucion_id, i.nombre
		FROM usuarios u
		LEFT JOIN roles r ON r.id = u.rol_id
		LEFT JOIN instituciones i ON u.institucion_id = i.id
		WHERE u.email = $1`
	err = database.DB.QueryRow(query, input.Email).Scan(&nombreUsuario, &storedHash, &rolID, &rolNombre, &activo, &institucionID, &institucionNombre)
	if err != nil {
		// No es usuario web: probar la tabla móvil.
		err = database.DB.QueryRow(`
			SELECT um.nombre, um.password_hash, COALESCE(um.rol_id, 0), COALESCE(r.nombre, ''), um.estado
			FROM usuarios_moviles um
			LEFT JOIN roles r ON r.id = um.rol_id
			WHERE um.correo = $1`, input.Email).Scan(&nombreUsuario, &storedHash, &rolID, &rolNombre, &activo)
	}

	if err != nil {
		log.Printf("Error buscando usuario por email (%s): %v", input.Email, err)
		http.Error(w, "Correo o contraseña incorrectos", http.StatusUnauthorized)
		return
	}
	if rolID == 0 {
		log.Printf("Login rechazado: usuario móvil sin rol asignado (%s)", input.Email)
		http.Error(w, "Tu cuenta no tiene un rol asignado. Contacta a un administrador.", http.StatusUnauthorized)
		return
	}

	// 2. Comparar la contraseña ingresada en texto plano con el hash de la BD
	err = bcrypt.CompareHashAndPassword([]byte(storedHash), []byte(input.Password))
	if err != nil {
		log.Printf("Contraseña incorrecta para el usuario: %s", input.Email)
		http.Error(w, "Correo o contraseña incorrectos", http.StatusUnauthorized)
		return
	}

	// 2b. Cuenta dada de baja: aunque la contraseña sea correcta, no entra.
	if !activo {
		log.Printf("Login rechazado: usuario dado de baja (%s)", input.Email)
		http.Error(w, "Tu cuenta fue dada de baja. Contacta a un administrador para reactivarla.", http.StatusUnauthorized)
		return
	}

	// 2c. Política de contraseña también al entrar: la contraseña debe
	// cumplir la misma regla que al registrar (mínimo 8 caracteres con
	// mayúscula, minúscula y número). Un usuario existente con contraseña
	// débil no entra hasta que un administrador le asigne una nueva.
	if !contrasenaSegura(input.Password) {
		log.Printf("Login rechazado: contraseña débil (%s)", input.Email)
		http.Error(w, "Tu contraseña no cumple con la política de seguridad (mínimo 8 caracteres con mayúscula, minúscula y número). Pide a un administrador que te asigne una contraseña nueva.", http.StatusUnauthorized)
		return
	}

	// 3. Generar el Token JWT
	expirationTime := time.Now().Add(24 * time.Hour)
	claims := claims{
		Email: input.Email,
		RolID: rolID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expirationTime),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString(jwtKey)
	if err != nil {
		http.Error(w, "Error al generar el token de acceso", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	var institucionIDResp interface{}
	var institucionResp interface{}
	if institucionID.Valid {
		institucionIDResp = int(institucionID.Int64)
	}
	if institucionNombre.Valid {
		institucionResp = institucionNombre.String
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"mensaje":        "Login exitoso",
		"token":          tokenString,
		"nombre":         nombreUsuario,
		"email":          input.Email,
		"correo":         input.Email,
		"rol_id":         rolID,
		"rol":            rolNombre,
		"institucion_id": institucionIDResp,
		"institucion":    institucionResp,
	})
}

// Función GetDashboardStats para atender la ruta /api/dashboard/stats
func GetDashboardStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	// La institución se resuelve desde el JWT (ver institucionParaConsulta
	// en solicitudes.go): un admin_institucion ve solo los números de su
	// institución; sin institución, los conteos quedan en 0.
	instID := institucionParaConsulta(r)

	var uniDisponibles, volumenDisponibleML, proxCaducar, SolPendientes, nivCriticos int

	// 2. Unidades disponibles (Si instID es 0 trae todo, si tiene valor filtra por institución)
	err := database.DB.QueryRow(`
		SELECT COUNT(h.id), COALESCE(SUM(h.volumen_ml), 0) FROM hemocomponentes h
		JOIN estados_hemocomponente e ON h.estado_id = e.id
		WHERE e.nombre ILIKE 'disponible' AND ($1 = 0 OR h.institucion_id = $1)
	`, instID).Scan(&uniDisponibles, &volumenDisponibleML)
	if err != nil {
		log.Printf("Error al consultar unidades disponibles: %v", err)
	}

	// 3. Próximas a caducar
	err = database.DB.QueryRow(`
		SELECT COUNT(h.id) FROM hemocomponentes h 
		JOIN estados_hemocomponente e ON h.estado_id = e.id
		WHERE e.nombre ILIKE 'disponible'
		  AND h.fecha_caducidad BETWEEN CURRENT_DATE AND CURRENT_DATE + INTERVAL '7 days'
		  AND ($1 = 0 OR h.institucion_id = $1)
	`, instID).Scan(&proxCaducar)
	if err != nil {
		log.Printf("Error al consultar las unidades a caducar: %v", err)
	}

	// 4. Solicitudes pendientes
	err = database.DB.QueryRow(`
		SELECT COUNT(s.id) FROM solicitudes_emergencia s
		JOIN estados_solicitud e ON s.estado_id = e.id
		WHERE e.nombre ILIKE 'pendiente'
		  AND ($1 = 0 OR s.institucion_solicitante_id = $1)
	`, instID).Scan(&SolPendientes)
	if err != nil {
		log.Printf("Aviso: Solicitudes pendientes vacías o sin tabla: %v", err)
		SolPendientes = 0
	}

	// 5. Niveles críticos — definición ÚNICA (ver celdasCriticas en
	// solicitudes.go): combinaciones DISTINTAS (8 tipos × 4 columnas = 32
	// máximo) con disponibles <= mínimo, el mismo conteo que la página
	// de Stock (bajo mínimo + sin existencias). Antes esta consulta
	// cruzaba tipos_sangre × tipos_hemocomponente (5 filas, "Paquete
	// globular" aparte del concentrado) y llegaba a 39, imposible
	// sobre el máximo real de 32. Para admin general (instID 0) el
	// conteo es GLOBAL (toda la red junta, no por institución): una
	// combinación cuenta como crítica si el total de la red está por
	// debajo de su mínimo.
	_, bajoMinimo, sinExistencias, err := celdasCriticas(instID)
	if err != nil {
		log.Printf("Aviso: no se pudo calcular niveles críticos: %v", err)
		nivCriticos = 0
	} else {
		nivCriticos = bajoMinimo + sinExistencias
	}

	// Responder con el JSON estructurado
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]int{
		"totalUnidades":         uniDisponibles,
		"volumenDisponibleMl":   volumenDisponibleML,
		"proximasCaducar":       proxCaducar,
		"solicitudesPendientes": SolPendientes,
		"nivelesCriticos":       nivCriticos,
	})
}

// 1. Obtener stock agrupado por tipo sanguíneo para la gráfica.
// Cuenta SOLO unidades disponibles y SOLO de la institución del usuario
// (misma semántica que GetDashboardStats): rol 1 ve todas las
// instituciones, rol 2/3 solo la suya, y sin institución todo queda en 0.
// Los 8 tipos de sangre siempre aparecen (con 0 si no hay unidades), por
// eso los filtros van en la condición del LEFT JOIN, nunca en un WHERE.
func GetStockPorTipo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	instID := institucionParaConsulta(r)

	// Crítico con la definición ÚNICA (celdasCriticas en solicitudes.go):
	// por cada combinación (tipo sanguíneo × columna de la matriz, 32 en
	// total) se compara el disponible con su mínimo; un tipo es crítico
	// si ALGUNA de sus 4 combinaciones está por debajo de su mínimo
	// (incluidas las sin existencias). Así, una barra roja en la gráfica
	// implica al menos una combinación contada en el KPI del Dashboard.
	celdas, _, _, err := celdasCriticas(instID)
	if err != nil {
		http.Error(w, "Error al consultar stock por tipo", http.StatusInternalServerError)
		return
	}

	type StockTipo struct {
		Tipo           string `json:"tipo"`
		Hemocomponente string `json:"hemocomponente"`
		Cantidad       int    `json:"cantidad"`
		Unidades       int    `json:"unidades"`
		VolumenML      int    `json:"volumenMl"`
		StockMinimo    int    `json:"stockMinimo"`
		StockMinimoML  int    `json:"stockMinimoMl"`
		Estado         string `json:"estado"`
		EsCritico      bool   `json:"esCritico"`
	}

	nombreColumnas := map[string]string{"sangreTotal": "Sangre total", "concEritrocitario": "Concentrado eritrocitario", "plasmaFresco": "Plasma fresco", "plaquetas": "Plaquetas"}
	stockList := []StockTipo{}
	for _, tipo := range ordenTiposSangre {
		for _, c := range celdas {
			if c.Tipo != tipo {
				continue
			}
			stockList = append(stockList, StockTipo{Tipo: tipo, Hemocomponente: nombreColumnas[c.Col], Cantidad: c.Cant, Unidades: c.Cant, VolumenML: c.VolumenML, StockMinimo: c.Min, StockMinimoML: c.MinimoML, Estado: c.Estado, EsCritico: c.Estado != "normal"})
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(stockList)
}

// 2. Obtener solicitudes recientes para el dashboard
func GetSolicitudesRecientes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	rows, err := database.DB.Query(`
        SELECT s.id, ts.grupo_abo || ts.factor_rh AS tipo_sangre, 
               i.nombre AS institucion, sd.cantidad, es.nombre AS estado
        FROM solicitudes_emergencia s
        JOIN instituciones i ON s.institucion_solicitante_id = i.id
        JOIN solicitud_detalles sd ON s.id = sd.solicitud_id
        JOIN tipos_sangre ts ON sd.tipo_sangre_id = ts.id
        JOIN estados_solicitud es ON s.estado_id = es.id
        ORDER BY s.fecha_solicitud DESC
        LIMIT 5;
    `)
	if err != nil {
		http.Error(w, "Error al consultar solicitudes recientes", http.StatusInternalServerError)
		return
	}
	// Colocamos el defer inmediatamente aquí también
	defer rows.Close()

	type SolicitudReciente struct {
		ID          int    `json:"id"`
		TipoSangre  string `json:"tipoSangre"`
		Institucion string `json:"institucion"`
		Cantidad    int    `json:"unidades"`
		Estado      string `json:"estado"`
	}

	var solicitudes []SolicitudReciente
	for rows.Next() {
		var sol SolicitudReciente
		var idInt int
		if err := rows.Scan(&idInt, &sol.TipoSangre, &sol.Institucion, &sol.Cantidad, &sol.Estado); err != nil {
			continue
		}
		sol.ID = idInt
		solicitudes = append(solicitudes, sol)
	}

	// Verificación de errores en el bucle de solicitudes
	if err = rows.Err(); err != nil {
		http.Error(w, "Error al procesar las solicitudes recientes", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(solicitudes)
}

// GetActividadReciente atiende GET /api/dashboard/actividad y alimenta la
// tabla "Actividad reciente" del Dashboard.
// Antes esa tabla estaba cableada a un estado vacío (useState([])) y nunca
// mostraba nada. La tabla auditoria_logs existe en el esquema pero NUNCA
// se escribe (ningún handler hace INSERT en ella), así que la actividad
// se construye de lo que sí existe: unidades registradas (hemocomponentes)
// y solicitudes (solicitudes_emergencia), ordenadas por fecha DESC.
// hemocomponentes no guarda quién registró la unidad, así que el
// responsable de una unidad es su institución. El ámbito es el mismo
// que el resto del Dashboard (institucionParaConsulta).
type actividadReciente struct {
	Folio       string `json:"folio"`
	Operacion   string `json:"operacion"`
	Responsable string `json:"responsable"`
	FechaHora   string `json:"fechaHora"`
}

func GetActividadReciente(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	instID := institucionParaConsulta(r)
	if instID == -1 {
		writeJSON(w, http.StatusOK, []actividadReciente{})
		return
	}
	rows, err := database.DB.Query(`
		SELECT folio, operacion, responsable, fecha_hora FROM (
			SELECT h.codigo_unidad AS folio,
			       'Unidad registrada · ' || ts.grupo_abo || ts.factor_rh || ' · ' || th.componente AS operacion,
			       i.nombre AS responsable,
			       TO_CHAR(h.fecha_extraccion::timestamp, 'DD Mon YYYY') AS fecha_hora,
			       h.fecha_extraccion::timestamp AS fecha_ord
			FROM hemocomponentes h
			JOIN tipos_sangre ts ON ts.id = h.tipo_sangre_id
			JOIN tipos_hemocomponente th ON th.id = h.tipo_hemocomponente_id
			JOIN instituciones i ON i.id = h.institucion_id
			WHERE ($1 = 0 OR h.institucion_id = $1)
			UNION ALL
			SELECT 'SOL-' || LPAD(s.id::text, 4, '0') AS folio,
			       'Solicitud registrada · ' || STRING_AGG(DISTINCT ts.grupo_abo || ts.factor_rh || ' · ' || th.componente, ', ') AS operacion,
			       u.nombre AS responsable,
			       TO_CHAR(s.fecha_solicitud AT TIME ZONE 'America/Mexico_City', 'DD/MM/YYYY HH24:MI') AS fecha_hora,
			       s.fecha_solicitud AS fecha_ord
			FROM solicitudes_emergencia s
			JOIN solicitud_detalles sd ON sd.solicitud_id = s.id
			JOIN tipos_sangre ts ON ts.id = sd.tipo_sangre_id
			JOIN tipos_hemocomponente th ON th.id = sd.tipo_hemocomponente_id
			JOIN usuarios u ON u.id = s.usuario_solicitante_id
			WHERE ($1 = 0 OR s.institucion_solicitante_id = $1)
			GROUP BY s.id, u.nombre, s.fecha_solicitud
		) a
		ORDER BY fecha_ord DESC
		LIMIT 8
	`, instID)
	if err != nil {
		log.Printf("Error al consultar actividad reciente: %v", err)
		http.Error(w, "Error al obtener actividad reciente", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	actividad := []actividadReciente{}
	for rows.Next() {
		var a actividadReciente
		if err := rows.Scan(&a.Folio, &a.Operacion, &a.Responsable, &a.FechaHora); err != nil {
			continue
		}
		actividad = append(actividad, a)
	}
	writeJSON(w, http.StatusOK, actividad)
}

// RegistrarUnidad atiende la ruta POST /api/unidades
type UnidadInput struct {
	Codigo          string `json:"codigo"`         // IGNORADO: el código lo genera el servidor (UN-0000, UN-0001, ...)
	TipoSangre      string `json:"tipoSangre"`     // Ej: "O+"
	Hemocomponente  string `json:"hemocomponente"` // Ej: "Concentrado eritrocitario"
	Volumen         string `json:"volumen"`
	FechaExtraccion string `json:"fechaExtraccion"`
	FechaCaducidad  string `json:"fechaCaducidad"`
	Estado          string `json:"estado"` // "Disponible"
	InstitucionID   int    `json:"institucion_id"`
}

// generarCodigoUnidad calcula el siguiente código de unidad dentro de la
// transacción: MAX del sufijo numérico de los códigos UN-#### existentes + 1.
// La tabla se bloquea en modo exclusivo durante el cálculo y la inserción
// para que dos registros simultáneos no generen el mismo código
// (codigo_unidad es UNIQUE). Si la tabla está vacía, el primer código es
// UN-0000; si ya hay unidades, sigue desde la mayor existente para no
// duplicar códigos.
func generarCodigoUnidad(tx *sql.Tx) (string, error) {
	if _, err := tx.Exec(`LOCK TABLE hemocomponentes IN EXCLUSIVE MODE`); err != nil {
		return "", err
	}
	var maxCodigo sql.NullInt64
	err := tx.QueryRow(`
		SELECT MAX(CAST(SUBSTRING(codigo_unidad FROM '^UN-([0-9]+)$') AS INTEGER))
		FROM hemocomponentes`).Scan(&maxCodigo)
	if err != nil {
		return "", err
	}
	siguiente := 0
	if maxCodigo.Valid {
		siguiente = int(maxCodigo.Int64) + 1
	}
	return fmt.Sprintf("UN-%04d", siguiente), nil
}

func RegistrarUnidad(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	var input UnidadInput
	err := json.NewDecoder(r.Body).Decode(&input)
	if err != nil {
		http.Error(w, "Error al leer los datos de la unidad", http.StatusBadRequest)
		return
	}

	// La institución se resuelve desde el JWT, no del body: un
	// admin_institucion solo registra unidades para su propia institución.
	// Admin general (rol_id 1) puede indicar institucion_id.
	sesion, ok := sesionDesdeToken(r)
	if !ok {
		http.Error(w, "Token de autorización requerido", http.StatusUnauthorized)
		return
	}
	var institucionID int
	if sesion.RolID == 1 {
		if input.InstitucionID <= 0 {
			http.Error(w, "institucion_id es obligatorio para el admin general", http.StatusBadRequest)
			return
		}
		institucionID = input.InstitucionID
	} else {
		if sesion.InstitucionID == nil {
			http.Error(w, "Tu usuario no tiene institución asignada. Pide al administrador general que te asigne una institución.", http.StatusBadRequest)
			return
		}
		institucionID = *sesion.InstitucionID
	}

	// Validación de fechas (punto 3a del QA): antes las fechas iban
	// directo al INSERT sin validar, y la BD tiene unidades con
	// extracción futura y caducidad anterior a la extracción (UN-20356,
	// UN-20355). Reglas: la extracción debe ser HOY (ni futura ni
	// anterior: una unidad extraída en días pasados ya no se registra),
	// la caducidad debe ser posterior a la extracción y no puede estar ya
	// vencida al registrar (caducar hoy sí se permite).
	fechaExtraccion, err := time.Parse("2006-01-02", strings.TrimSpace(input.FechaExtraccion))
	if err != nil {
		http.Error(w, "La fecha de extracción no es válida (usa el formato AAAA-MM-DD).", http.StatusBadRequest)
		return
	}
	fechaCaducidad, err := time.Parse("2006-01-02", strings.TrimSpace(input.FechaCaducidad))
	if err != nil {
		http.Error(w, "La fecha de caducidad no es válida (usa el formato AAAA-MM-DD).", http.StatusBadRequest)
		return
	}
	// "Hoy" en hora de México (America/Mexico_City), NO en la hora del
	// servidor: la VPS está en UTC y allí ya es mañana desde las 18:00
	// de México, así que una extracción de hoy en México se rechazaba
	// como "anterior a hoy". Se fija a medianoche UTC para que coincida
	// con el parseo de las fechas (YYYY-MM-DD = medianoche UTC).
	ahoraMexico := time.Now().In(zonaMexico())
	hoy := time.Date(ahoraMexico.Year(), ahoraMexico.Month(), ahoraMexico.Day(), 0, 0, 0, 0, time.UTC)
	if fechaExtraccion.After(hoy) {
		http.Error(w, "La fecha de extracción no puede ser futura.", http.StatusBadRequest)
		return
	}
	if fechaExtraccion.Before(hoy) {
		http.Error(w, "La fecha de extracción no puede ser anterior a hoy.", http.StatusBadRequest)
		return
	}
	if !fechaCaducidad.After(fechaExtraccion) {
		http.Error(w, "La fecha de caducidad debe ser posterior a la fecha de extracción.", http.StatusBadRequest)
		return
	}
	if fechaCaducidad.Before(hoy) {
		http.Error(w, "La fecha de caducidad ya está vencida.", http.StatusBadRequest)
		return
	}

	// 1. Obtener el ID del tipo de sangre (separando grupo ABO y factor Rh)
	var tipoSangreID int
	var grupoBO, factorRh string
	if len(input.TipoSangre) >= 2 {
		grupoBO = input.TipoSangre[:len(input.TipoSangre)-1]
		factorRh = input.TipoSangre[len(input.TipoSangre)-1:]
	} else {
		grupoBO = input.TipoSangre
		factorRh = "+"
	}

	err = database.DB.QueryRow(`
		SELECT id FROM tipos_sangre WHERE grupo_abo = $1 AND factor_rh = $2
	`, grupoBO, factorRh).Scan(&tipoSangreID)
	if err != nil {
		log.Printf("Error buscando tipo_sangre (%s, %s): %v", grupoBO, factorRh, err)
		http.Error(w, "Tipo sanguíneo no válido en la base de datos", http.StatusBadRequest)
		return
	}

	// 2. Obtener el ID del tipo de hemocomponente con la lógica compartida
	// (resolveHemocomponenteID, tolerante a acentos, mayúsculas y nombres
	// parciales). SIN fallback silencioso a un id arbitrario: si no se
	// resuelve, la unidad NO se guarda, porque antes se guardaba con el
	// tipo equivocado y el stock no la contaba en ninguna columna.
	tipoHemocomponenteID, err := resolveHemocomponenteID(input.Hemocomponente)
	if err != nil {
		http.Error(w, "Hemocomponente no válido: "+input.Hemocomponente, http.StatusBadRequest)
		return
	}

	// 3. Obtener el ID del estado (ej. "Disponible"; vacío = Disponible).
	// SIN fallback silencioso: si no existe en estados_hemocomponente, error.
	estadoNombre := strings.TrimSpace(input.Estado)
	if estadoNombre == "" {
		estadoNombre = "Disponible"
	}
	var estadoID int
	err = database.DB.QueryRow(`
		SELECT id FROM estados_hemocomponente WHERE nombre ILIKE $1
	`, estadoNombre).Scan(&estadoID)
	if err != nil {
		http.Error(w, "Estado no válido: "+estadoNombre, http.StatusBadRequest)
		return
	}
	volumenTexto := strings.TrimSpace(strings.ToLower(input.Volumen))
	volumenTexto = regexp.MustCompile(`[^0-9]`).ReplaceAllString(volumenTexto, "")
	volumenML := 0
	if volumenTexto != "" {
		volumenML, err = strconv.Atoi(volumenTexto)
		if err != nil || volumenML <= 0 {
			http.Error(w, "El volumen debe ser un número de mililitros mayor a cero.", http.StatusBadRequest)
			return
		}
	}
	if volumenML == 0 {
		_ = database.DB.QueryRow(`SELECT COALESCE(volumen_ml, 0) FROM tipos_hemocomponente WHERE id = $1`, tipoHemocomponenteID).Scan(&volumenML)
	}

	// 4. Insertar en hemocomponentes con el código generado por el servidor
	// (el codigo que mande el cliente se ignora). Si dos registros chocan
	// con la UNIQUE de codigo_unidad, se reintenta una sola vez.
	var nuevoID int
	var codigoGenerado string
	var insertErr error
	for intento := 0; intento < 2; intento++ {
		tx, errBegin := database.DB.Begin()
		if errBegin != nil {
			http.Error(w, "Error al iniciar la transacción", http.StatusInternalServerError)
			return
		}
		codigo, errGen := generarCodigoUnidad(tx)
		if errGen != nil {
			tx.Rollback()
			log.Printf("Error al generar código de unidad: %v", errGen)
			http.Error(w, "Error al generar el código de la unidad", http.StatusInternalServerError)
			return
		}
		errInsert := tx.QueryRow(`
			INSERT INTO hemocomponentes
			(codigo_unidad, tipo_sangre_id, tipo_hemocomponente_id, estado_id, institucion_id, fecha_extraccion, fecha_caducidad, volumen_ml)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			RETURNING id
		`, codigo, tipoSangreID, tipoHemocomponenteID, estadoID, institucionID, input.FechaExtraccion, input.FechaCaducidad, volumenML).Scan(&nuevoID)
		if errInsert != nil {
			tx.Rollback()
			if intento == 0 && strings.Contains(errInsert.Error(), "duplicate key") {
				continue
			}
			insertErr = errInsert
			break
		}
		if errCommit := tx.Commit(); errCommit != nil {
			insertErr = errCommit
			break
		}
		codigoGenerado = codigo
		insertErr = nil
		break
	}
	if insertErr != nil {
		log.Printf("Error al insertar unidad en BD: %v", insertErr)
		http.Error(w, "Error al registrar la unidad en la base de datos: "+insertErr.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"mensaje":   "Unidad registrada con éxito en la BD",
		"id":        nuevoID,
		"codigo":    codigoGenerado,
		"folio":     codigoGenerado,
		"volumenMl": volumenML,
	})
}

// RegistrarSalida registra la salida de una unidad del inventario
// (usada o caducada): cambia su estado a "Entregada" o "Caducada".
// POST /api/unidades/{id|folio}/salida  { "motivo": "usada" | "caducada" }
// Requiere token. Quien puede registrar unidades puede registrar salidas:
// la unidad debe ser de la institución del usuario (admin_general: de
// cualquiera). Al cambiar el estado, la unidad deja de contar como
// disponible en Dashboard/Stock (todos los conteos filtran 'disponible').
func RegistrarSalida(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	sesion, ok := sesionDesdeToken(r)
	if !ok {
		http.Error(w, "Token de autorización requerido", http.StatusUnauthorized)
		return
	}
	// /api/unidades/{id}/salida -> identificador = {id} (numérico o folio UN-XXXX).
	rest := strings.TrimPrefix(r.URL.Path, "/api/unidades/")
	identificador := strings.Trim(strings.TrimSuffix(rest, "/salida"), "/")
	if identificador == "" || strings.Contains(identificador, "/") {
		http.Error(w, "Ruta inválida: se espera /api/unidades/{id}/salida", http.StatusBadRequest)
		return
	}
	var input struct {
		Motivo string `json:"motivo"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "Error al leer los datos de la salida", http.StatusBadRequest)
		return
	}
	// "usada" -> Entregada, "caducada" -> Caducada (comparación sin acentos).
	motivo := normalizarNombre(input.Motivo)
	estadoNombre := ""
	switch motivo {
	case "usada", "usado", "utilizada", "utilizado":
		estadoNombre = "Entregada"
	case "caducada", "caducado", "vencida", "vencido":
		estadoNombre = "Caducada"
	default:
		http.Error(w, "Motivo no válido: usa \"usada\" o \"caducada\"", http.StatusBadRequest)
		return
	}
	// El estado se resuelve por nombre, tolerante a acentos (mismo
	// enfoque que resolvePorPatron). Si no existe en la BD, 400 claro.
	estadoID, err := resolvePorPatron("estados_hemocomponente", "%"+estadoNombre+"%")
	if err != nil {
		http.Error(w, "El estado '"+estadoNombre+"' no existe en la base de datos. Siembra los estados de hemocomponente (Reservada, Entregada, Por caducar, Caducada).", http.StatusBadRequest)
		return
	}
	// Buscar la unidad por id numérico o por código (folio UN-XXXX).
	var unidadID, unidadInstID, unidadTipoSangreID int
	var codigoUnidad, estadoActual string
	var errBuscar error
	consultaUnidad := `
		SELECT h.id, h.institucion_id, h.tipo_sangre_id, h.codigo_unidad, eh.nombre
		FROM hemocomponentes h JOIN estados_hemocomponente eh ON eh.id = h.estado_id
		WHERE %s = $1`
	if _, errNum := strconv.Atoi(identificador); errNum == nil {
		errBuscar = database.DB.QueryRow(fmt.Sprintf(consultaUnidad, "h.id"), identificador).Scan(&unidadID, &unidadInstID, &unidadTipoSangreID, &codigoUnidad, &estadoActual)
	} else {
		errBuscar = database.DB.QueryRow(fmt.Sprintf(consultaUnidad, "h.codigo_unidad"), identificador).Scan(&unidadID, &unidadInstID, &unidadTipoSangreID, &codigoUnidad, &estadoActual)
	}
	if errBuscar != nil {
		http.Error(w, "Unidad no encontrada", http.StatusNotFound)
		return
	}
	// Solo su institución (admin_general: cualquiera).
	if sesion.RolID != 1 {
		if sesion.InstitucionID == nil || unidadInstID != *sesion.InstitucionID {
			http.Error(w, "No puedes registrar la salida de una unidad de otra institución", http.StatusForbidden)
			return
		}
	}
	// Solo se puede dar salida a una unidad Disponible.
	if normalizarNombre(estadoActual) != "disponible" {
		http.Error(w, "La unidad ya no está disponible (estado actual: "+estadoActual+")", http.StatusBadRequest)
		return
	}
	if _, err := database.DB.Exec(`UPDATE hemocomponentes SET estado_id = $1 WHERE id = $2`, estadoID, unidadID); err != nil {
		log.Printf("Error al registrar salida de unidad %d: %v", unidadID, err)
		http.Error(w, "Error al registrar la salida de la unidad", http.StatusInternalServerError)
		return
	}
	// Aviso a donantes (corrección 5): si con esta salida el stock de
	// ese tipo acaba de entrar en mínimos, se avisa a los donantes de
	// ese tipo que nunca han donado.
	go revisarStockBajoTrasSalida(unidadTipoSangreID, unidadInstID)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"mensaje": "Salida registrada con éxito",
		"id":      unidadID,
		"folio":   codigoUnidad,
		"estado":  estadoNombre,
		"motivo":  motivo,
	})
}

func GetInstituciones(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	// Ubicación opcional del usuario móvil (?lat= &lon=): si viene, se
	// calcula la distancia a cada institución (el mapa de la app la
	// muestra y ordena por cercanía). Sin ubicación, distancia_km queda
	// en 0 y el cálculo lo hace la app con el GPS del teléfono.
	var latQ, lonQ float64
	var conUbicacion bool
	if latStr, lonStr := r.URL.Query().Get("lat"), r.URL.Query().Get("lon"); latStr != "" && lonStr != "" {
		if lat, err1 := strconv.ParseFloat(latStr, 64); err1 == nil {
			if lon, err2 := strconv.ParseFloat(lonStr, 64); err2 == nil {
				latQ, lonQ, conUbicacion = lat, lon, true
			}
		}
	}

	// Respuesta completa para el mapa de la app (modelo InstitutionModel):
	// dirección, colonia, CP, teléfono, horario, si está abierto, si es
	// pública, coordenadas y sitio web. La web solo lee id y nombre, así
	// que los campos extra no la afectan. Las columnas horario_apertura,
	// horario_cierre, sitio_web y es_publica las agrega la migración
	// 000006: sin ella, esta consulta falla.
	rows, err := database.DB.Query(`
		SELECT i.id, i.nombre, COALESCE(i.calle_numero, ''),
		       c.nombre, c.codigo_postal, COALESCE(i.telefono, ''),
		       i.horario_apertura, i.horario_cierre,
		       COALESCE(i.es_publica, true),
		       i.latitud, i.longitud, COALESCE(i.sitio_web, '')
		FROM instituciones i
		JOIN colonias c ON c.id = i.colonia_id
		WHERE i.activo
		ORDER BY i.nombre`)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	type Institucion struct {
		ID                int     `json:"id"`
		Nombre            string  `json:"nombre"`
		Direccion         string  `json:"direccion"`
		Colonia           string  `json:"colonia"`
		CodigoPostal      string  `json:"codigo_postal"`
		Telefono          string  `json:"telefono"`
		Horario           string  `json:"horario"`
		DistanciaKm       float64 `json:"distancia_km"`
		TiempoMinutosAuto *int    `json:"tiempo_minutos_auto"`
		EstaAbierto       bool    `json:"esta_abierto"`
		EsPublica         bool    `json:"es_publica"`
		EstadoHorario     string  `json:"estado_horario"`
		Latitud           float64 `json:"latitud"`
		Longitud          float64 `json:"longitud"`
		SitioWeb          string  `json:"sitio_web"`
	}

	ahora := time.Now().In(zonaMexico())
	minutosAhora := ahora.Hour()*60 + ahora.Minute()

	lista := []Institucion{}
	for rows.Next() {
		var i Institucion
		var calle, colonia, cp, telefono, sitioWeb string
		var apertura, cierre sql.NullTime
		var lat, lon sql.NullFloat64
		if err := rows.Scan(&i.ID, &i.Nombre, &calle, &colonia, &cp, &telefono,
			&apertura, &cierre, &i.EsPublica, &lat, &lon, &sitioWeb); err != nil {
			continue
		}
		i.Colonia = colonia
		i.CodigoPostal = cp
		i.Telefono = telefono
		i.SitioWeb = sitioWeb
		if lat.Valid {
			i.Latitud = lat.Float64
		}
		if lon.Valid {
			i.Longitud = lon.Float64
		}
		// Dirección como la muestra la app: "Av. Independencia 120,
		// Col. Centro, C.P. 68000".
		partes := []string{}
		if strings.TrimSpace(calle) != "" {
			partes = append(partes, strings.TrimSpace(calle))
		}
		if strings.TrimSpace(colonia) != "" {
			partes = append(partes, "Col. "+strings.TrimSpace(colonia))
		}
		if strings.TrimSpace(cp) != "" {
			partes = append(partes, "C.P. "+strings.TrimSpace(cp))
		}
		i.Direccion = strings.Join(partes, ", ")
		// Horario y si está abierto (hora de Oaxaca).
		if apertura.Valid && cierre.Valid {
			i.Horario = apertura.Time.Format("15:04") + " – " + cierre.Time.Format("15:04")
			apMin := apertura.Time.Hour()*60 + apertura.Time.Minute()
			ciMin := cierre.Time.Hour()*60 + cierre.Time.Minute()
			i.EstaAbierto = minutosAhora >= apMin && minutosAhora < ciMin
			if i.EstaAbierto {
				i.EstadoHorario = "Hasta las " + cierre.Time.Format("15:04")
			} else {
				i.EstadoHorario = "Abre a las " + apertura.Time.Format("15:04")
			}
		} else {
			i.Horario = "Sin horario registrado"
			i.EstaAbierto = true
			i.EstadoHorario = "Horario no registrado"
		}
		// Distancia y tiempo estimado en auto (30 km/h) si hay ubicación.
		if conUbicacion && lat.Valid && lon.Valid {
			d := distanciaKm(latQ, lonQ, lat.Float64, lon.Float64)
			i.DistanciaKm = float64(int(d*10+0.5)) / 10
			if i.DistanciaKm > 0 {
				min := int(i.DistanciaKm*2 + 0.5)
				if min < 1 {
					min = 1
				}
				i.TiempoMinutosAuto = &min
			}
		}
		lista = append(lista, i)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(lista)
}

// findOrCreateColonia busca una colonia por (nombre, codigo_postal) y la
// crea si no existe (la UNIQUE de colonias evita duplicados). Devuelve su id.
func findOrCreateColonia(nombre, codigoPostal string) (int, error) {
	var id int
	err := database.DB.QueryRow(`
		INSERT INTO colonias (nombre, codigo_postal) VALUES ($1, $2)
		ON CONFLICT (nombre, codigo_postal) DO NOTHING
		RETURNING id`, nombre, codigoPostal).Scan(&id)
	if err == nil {
		return id, nil
	}
	// Ya existía (DO NOTHING no devolvió fila): buscar su id.
	err2 := database.DB.QueryRow(
		`SELECT id FROM colonias WHERE nombre = $1 AND codigo_postal = $2`,
		nombre, codigoPostal).Scan(&id)
	if err2 != nil {
		return 0, err2
	}
	return id, nil
}

// RegistrarInstitucion atiende la ruta POST /api/instituciones
func RegistrarInstitucion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	// 1. Validar token y rol de Admin General...
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" {
		http.Error(w, "Token de autorización requerido", http.StatusUnauthorized)
		return
	}
	tokenStr := strings.TrimPrefix(authHeader, "Bearer ")
	claims := &claims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(token *jwt.Token) (interface{}, error) {
		return jwtKey, nil
	})
	if err != nil || !token.Valid || claims.RolID != 1 {
		http.Error(w, "Acceso denegado", http.StatusForbidden)
		return
	}

	// 2. Estructura que incluye colonia_id
	var input struct {
		Nombre            string `json:"nombre"`
		TipoInstitucionID int    `json:"tipo_institucion_id"`
		ColoniaID         int    `json:"colonia_id"`
		ColoniaNombre     string `json:"colonia_nombre"`
		CodigoPostal      string `json:"codigo_postal"`
		Telefono          string `json:"telefono"`
		CalleNumero       string `json:"calle_numero"`
		Activo            *bool  `json:"activo"`
	}

	err = json.NewDecoder(r.Body).Decode(&input)
	if err != nil {
		http.Error(w, "Error al leer los datos", http.StatusBadRequest)
		return
	}

	// 3. Resolver la colonia (regla documentada):
	// - Si viene colonia_nombre no vacío, se busca/crea una colonia con ese
	//   nombre + código postal (ON CONFLICT no duplica) y se usa su id.
	// - Si viene colonia_id Y codigo_postal distinto al CP almacenado de esa
	//   colonia, NO se sobrescribe: se crea una colonia nueva con el mismo
	//   nombre y el nuevo CP (misma lógica find-or-create) y se usa su id.
	// - Si viene solo colonia_id, comportamiento actual.
	coloniaID := input.ColoniaID
	if strings.TrimSpace(input.ColoniaNombre) != "" {
		cp := strings.TrimSpace(input.CodigoPostal)
		if cp == "" {
			http.Error(w, "El código postal es obligatorio para una colonia nueva", http.StatusBadRequest)
			return
		}
		id, errCol := findOrCreateColonia(strings.TrimSpace(input.ColoniaNombre), cp)
		if errCol != nil {
			log.Printf("Error al resolver colonia nueva: %v", errCol)
			http.Error(w, "Error al registrar la colonia: "+errCol.Error(), http.StatusInternalServerError)
			return
		}
		coloniaID = id
	} else if coloniaID != 0 && strings.TrimSpace(input.CodigoPostal) != "" {
		var nombreCol, cpActual string
		errCol := database.DB.QueryRow(`SELECT nombre, codigo_postal FROM colonias WHERE id = $1`, coloniaID).Scan(&nombreCol, &cpActual)
		if errCol == nil && cpActual != strings.TrimSpace(input.CodigoPostal) {
			id, errCol2 := findOrCreateColonia(nombreCol, strings.TrimSpace(input.CodigoPostal))
			if errCol2 != nil {
				log.Printf("Error al crear colonia con nuevo CP: %v", errCol2)
				http.Error(w, "Error al registrar la colonia: "+errCol2.Error(), http.StatusInternalServerError)
				return
			}
			coloniaID = id
		}
	}
	if coloniaID == 0 {
		http.Error(w, "Se requiere una colonia (colonia_id o colonia_nombre)", http.StatusBadRequest)
		return
	}

	activo := true
	if input.Activo != nil {
		activo = *input.Activo
	}
	var nuevoID int
	query := `
		INSERT INTO instituciones (nombre, tipo_institucion_id, colonia_id, telefono, calle_numero, activo)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id
	`
	err = database.DB.QueryRow(query, input.Nombre, input.TipoInstitucionID, coloniaID, input.Telefono, input.CalleNumero, activo).Scan(&nuevoID)
	if err != nil {
		log.Printf("Error al registrar institución en BD: %v", err)
		http.Error(w, "Error al registrar la institución en la base de datos: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Colonia resuelta (nueva o existente): se devuelve para que el
	// frontend pueda añadirla a su lista sin esperar a recargar el
	// catálogo (ver ModalRegistrarInsti: tras guardar, la colonia recién
	// creada ya es elegible para el siguiente hospital).
	var colNombre, colCP string
	_ = database.DB.QueryRow(`SELECT nombre, codigo_postal FROM colonias WHERE id = $1`, coloniaID).Scan(&colNombre, &colCP)

	// Geocodificación automática (Nominatim/OpenStreetMap, gratis): busca
	// las coordenadas de la dirección y las guarda, para que la institución
	// nazca ya con pin, distancia y ruta en el mapa. Best-effort: si no se
	// encuentra, queda sin coordenadas (como antes) y se ponen después con
	// un UPDATE; el registro no falla por esto. El mapa sigue siendo
	// Mapbox: Nominatim solo convierte la dirección en números.
	lat, lon := 0.0, 0.0
	if la, lo, ok := geocodificarInstitucion(input.Nombre, input.CalleNumero, colNombre, colCP); ok {
		if _, errGeo := database.DB.Exec(`UPDATE instituciones SET latitud = $1, longitud = $2 WHERE id = $3`, la, lo, nuevoID); errGeo == nil {
			lat, lon = la, lo
		} else {
			log.Printf("Geocodificación: no se pudo guardar (%v)", errGeo)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"mensaje":  "Institución registrada con éxito",
		"id":       nuevoID,
		"latitud":  lat,
		"longitud": lon,
		"colonia": map[string]interface{}{
			"id":            coloniaID,
			"nombre":        colNombre,
			"codigo_postal": colCP,
		},
	})
}

// 1. Obtener los usuarios registrados (con el nombre de su institución y rol).
// Ámbito por rol (el filtro lo aplica el backend, no el frontend):
//   - admin general (rol_id 1): todos los usuarios.
//   - admin institucional (rol_id 2): solo los que ÉL creó (creado_por = su id);
//     si no ha creado ninguno, la lista viene vacía.
//   - personal médico (rol_id 3): 403, este módulo es solo de administradores.
func GetUsuarios(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	sesion, ok := sesionDesdeToken(r)
	if !ok {
		http.Error(w, "Token de autorización requerido", http.StatusUnauthorized)
		return
	}

	query := `
		SELECT u.id, u.nombre, u.email,
		       COALESCE(r.nombre, 'Sin Rol') as rol,
		       COALESCE(i.nombre, 'Sin Institución') as institucion,
		       u.institucion_id,
		       u.estado, u.created_at
		FROM usuarios u
		LEFT JOIN roles r ON u.rol_id = r.id
		LEFT JOIN instituciones i ON u.institucion_id = i.id
	`
	var args []interface{}
	switch {
	case sesion.RolID == 1:
		// Sin filtro: el admin general ve a todos.
	case sesion.RolID == 2:
		query += ` WHERE u.creado_por = $1`
		args = append(args, sesion.ID)
	default:
		http.Error(w, "Este módulo es solo para administradores", http.StatusForbidden)
		return
	}
	query += ` ORDER BY u.id DESC`

	rows, err := database.DB.Query(query, args...)
	if err != nil {
		log.Printf("Error al consultar usuarios en BD: %v", err)
		http.Error(w, "Error al obtener usuarios: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	type UsuarioResponse struct {
		ID            int    `json:"id"`
		Nombre        string `json:"nombre"`
		Email         string `json:"email"`
		Rol           string `json:"rol"`
		Institucion   string `json:"institucion"`
		InstitucionID *int   `json:"institucion_id"`
		Activo        bool   `json:"activo"`
		CreatedAt     string `json:"created_at"`
	}

	var usuarios []UsuarioResponse
	for rows.Next() {
		var u UsuarioResponse
		var createdAt sql.NullString // Para manejar timestamps de forma segura
		var instID sql.NullInt64
		err := rows.Scan(&u.ID, &u.Nombre, &u.Email, &u.Rol, &u.Institucion, &instID, &u.Activo, &createdAt)
		if instID.Valid {
			v := int(instID.Int64)
			u.InstitucionID = &v
		}
		if err != nil {
			log.Printf("Error escaneando usuario: %v", err)
			continue
		}
		if createdAt.Valid {
			u.CreatedAt = createdAt.String
		} else {
			u.CreatedAt = "N/A"
		}
		usuarios = append(usuarios, u)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(usuarios)
}

// 2. Eliminar un usuario por su ID (admin general: cualquiera;
// admin institucional: solo los que él creó; personal médico: prohibido).
func EliminarUsuario(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	sesion, ok := sesionDesdeToken(r)
	if !ok {
		http.Error(w, "Token de autorización requerido", http.StatusUnauthorized)
		return
	}
	if sesion.RolID == 3 {
		http.Error(w, "Acceso denegado", http.StatusForbidden)
		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/api/usuarios/")
	userID := strings.TrimSpace(path)

	if userID == "" {
		http.Error(w, "ID de usuario inválido", http.StatusBadRequest)
		return
	}

	// Todo en una transacción: si algo falla, no queda el usuario a
	// medias (p. ej. sin solicitudes pero sin borrar).
	tx, err := database.DB.Begin()
	if err != nil {
		http.Error(w, "Error al eliminar el usuario en la base de datos", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	// 0. El usuario debe existir y, si quien borra es admin institucional
	// (rol 2), debe ser uno que ÉL creó. Se comprueba ANTES de limpiar
	// nada: si no es suyo, no se toca ningún dependiente.
	var creadoPor sql.NullInt64
	err = tx.QueryRow(`SELECT creado_por FROM usuarios WHERE id = $1`, userID).Scan(&creadoPor)
	if err != nil {
		http.Error(w, "Usuario no encontrado", http.StatusNotFound)
		return
	}
	if sesion.RolID == 2 && (!creadoPor.Valid || int(creadoPor.Int64) != sesion.ID) {
		http.Error(w, "Usuario no encontrado", http.StatusNotFound)
		return
	}

	// 1. Dependientes que impiden el DELETE por llave foránea. Antes solo
	// se limpiaban las solicitudes donde era solicitante, así que borrar
	// a un usuario sin institución —o con notificaciones, auditoría,
	// respuestas o usuarios creados— fallaba con error 500:
	// - notificaciones dirigidas a él (usuario_id NOT NULL).
	// - registros de auditoría suyos.
	// - respuestas suyas: quedan en NULL (la solicitud y su asignación
	//   siguen existiendo, solo pierden el autor).
	// - usuarios que él creó: quedan sin creador (los sigue viendo solo
	//   el admin general).
	// - solicitudes donde es solicitante: se eliminan (como antes).
	limpiezas := []string{
		`DELETE FROM notificaciones WHERE usuario_id = $1`,
		`DELETE FROM auditoria_logs WHERE usuario_id = $1`,
		`UPDATE asignaciones_unidades SET usuario_responde_id = NULL WHERE usuario_responde_id = $1`,
		`UPDATE solicitudes_emergencia SET usuario_responde_id = NULL WHERE usuario_responde_id = $1`,
		`UPDATE usuarios SET creado_por = NULL WHERE creado_por = $1`,
		`DELETE FROM solicitudes_emergencia WHERE usuario_solicitante_id = $1`,
	}
	for _, q := range limpiezas {
		if _, err := tx.Exec(q, userID); err != nil {
			log.Printf("Error al limpiar dependientes del usuario %s: %v", userID, err)
			http.Error(w, "Error al eliminar el usuario en la base de datos", http.StatusInternalServerError)
			return
		}
	}

	// 2. Borrar físicamente al usuario.
	result, err := tx.Exec(`DELETE FROM usuarios WHERE id = $1`, userID)
	if err != nil {
		log.Printf("Error al eliminar usuario en BD: %v", err)
		http.Error(w, "Error al eliminar el usuario en la base de datos", http.StatusInternalServerError)
		return
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		http.Error(w, "Usuario no encontrado", http.StatusNotFound)
		return
	}

	if err := tx.Commit(); err != nil {
		log.Printf("Error al confirmar eliminación de usuario: %v", err)
		http.Error(w, "Error al eliminar el usuario en la base de datos", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"mensaje": "Usuario eliminado permanentemente"})
}

// 3. Dar de baja o reactivar un usuario (admin general: cualquiera;
// admin institucional: solo los que él creó; personal médico: prohibido).
// PATCH /api/usuarios/{id}/estado  { "estado": true|false }
// El usuario dado de baja sigue en la lista (para poder reactivarlo) y
// el Login lo rechaza (ver Login): no puede entrar hasta reactivarlo.
func CambiarEstadoUsuario(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	sesion, ok := sesionDesdeToken(r)
	if !ok {
		http.Error(w, "Token de autorización requerido", http.StatusUnauthorized)
		return
	}
	if sesion.RolID == 3 {
		http.Error(w, "Acceso denegado", http.StatusForbidden)
		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/api/usuarios/")
	userID := strings.Trim(strings.TrimSuffix(path, "/estado"), "/")
	if userID == "" || strings.Contains(userID, "/") {
		http.Error(w, "ID de usuario inválido", http.StatusBadRequest)
		return
	}

	var input struct {
		Estado *bool `json:"estado"`
		Activo *bool `json:"activo"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "Error al leer los datos", http.StatusBadRequest)
		return
	}
	nuevoEstado := input.Estado
	if nuevoEstado == nil {
		nuevoEstado = input.Activo
	}
	if nuevoEstado == nil {
		http.Error(w, "Se requiere el campo estado (true para reactivar, false para dar de baja)", http.StatusBadRequest)
		return
	}

	// Un admin institucional solo puede cambiar el estado de los usuarios
	// que él creó (misma regla que EliminarUsuario).
	var query string
	var args []interface{}
	if sesion.RolID == 2 {
		query = `UPDATE usuarios SET estado = $1 WHERE id = $2 AND creado_por = $3`
		args = []interface{}{*nuevoEstado, userID, sesion.ID}
	} else {
		query = `UPDATE usuarios SET estado = $1 WHERE id = $2`
		args = []interface{}{*nuevoEstado, userID}
	}
	result, err := database.DB.Exec(query, args...)
	if err != nil {
		log.Printf("Error al cambiar estado del usuario %s: %v", userID, err)
		http.Error(w, "Error al actualizar el estado del usuario", http.StatusInternalServerError)
		return
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		http.Error(w, "Usuario no encontrado", http.StatusNotFound)
		return
	}

	mensaje := "Usuario dado de baja"
	if *nuevoEstado {
		mensaje = "Usuario reactivado"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"mensaje": mensaje,
		"estado":  *nuevoEstado,
	})
}
