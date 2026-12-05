import React, { useState, useEffect } from 'react';
import { obtenerUsuarioSesion } from '../../services/sesionService';
import './RegistroUnidades.css';
import ModalRegistroUnidad from './ModalRegistroUnidad';
import ModalRegistrarSalida from './ModalRegistrarSalida';
import ModalAviso from '../../components/common/ModalAviso';
import { Sidebar, Navbar } from '../../components/layout';
import { getUnidades, registrarSalida } from '../../services/unidadesService';
import { obtenerHemocomponentes, obtenerTiposSangre, normalizarHemocomponente } from '../../services/catalogosService';

// "Por caducar" es una condición CALCULADA, no un estado guardado en la
// BD: ningún código pone jamás "Por caducar" en estados_hemocomponente
// (las unidades nacen "Disponible" y solo cambian a Entregada/Caducada
// con la salida). Por eso el filtro de Estado nunca encontraba nada al
// elegir "Por caducar", aunque hubiera unidades por vencer en 1 o 3
// días. Se usa la misma definición que el backend (diasCaducidadStock
// = 7 en solicitudes.go / GetStock): Disponible y caducidad entre hoy
// y hoy + 7 días.
const DIAS_POR_CADUCAR = 7;

// Fecha de hoy en formato YYYY-MM-DD.
const hoyISO = () => {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
};

const sumarDiasISO = (iso, dias) => {
  const d = new Date(`${iso}T00:00:00`);
  d.setDate(d.getDate() + dias);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
};

// Normaliza una fecha a YYYY-MM-DD. La API la manda así; se acepta
// también DD/MM/YYYY por si la vista la muestra en ese formato.
const parsearFecha = (s) => {
  if (!s) return null;
  const t = String(s).trim();
  let m = t.match(/^(\d{4})-(\d{2})-(\d{2})$/);
  if (m) return `${m[1]}-${m[2]}-${m[3]}`;
  m = t.match(/^(\d{2})\/(\d{2})\/(\d{4})$/);
  if (m) return `${m[3]}-${m[2]}-${m[1]}`;
  return null;
};

// ¿La unidad está por caducar? Disponible y vence hoy o en los próximos
// 7 días. Una unidad ya vencida no es "por caducar" (su estado real es
// Caducada al darle salida, o sigue Disponible vencida si nadie la
// mueve: el filtro de Caducada es el que la busca por estado guardado).
const esPorCaducar = (u) => {
  if (String(u.estado || '').toLowerCase() !== 'disponible') return false;
  const cad = parsearFecha(u.caducidad);
  if (!cad) return false;
  const hoy = hoyISO();
  return cad >= hoy && cad <= sumarDiasISO(hoy, DIAS_POR_CADUCAR);
};

export default function RegistroUnidades({ usuario, onCambiarModulo, onLogout }) {
  const [isModalOpen, setIsModalOpen] = useState(false);

  // Salida de unidad (usada / caducada): la unidad seleccionada, el
  // motivo elegido y el aviso de resultado (modal, nunca alert).
  const [salidaUnidad, setSalidaUnidad] = useState(null);
  const [motivoSalida, setMotivoSalida] = useState('usada');
  const [salidaCargando, setSalidaCargando] = useState(false);
  const [aviso, setAviso] = useState(null);

  const [busquedaFolio, setBusquedaFolio] = useState('');
  const [filtroTipo, setFiltroTipo] = useState('todos');
  const [filtroHemo, setFiltroHemo] = useState('todos');
  const [filtroEstado, setFiltroEstado] = useState('todos');
  const [ordenUnidades, setOrdenUnidades] = useState('recientes');

  // LISTA DE UNIDADES REGISTRADAS
  const [unidades, setUnidades] = useState([]);

  // Opciones de los filtros: del catálogo real de la BD, no hardcodeadas.
  // Si el catálogo falla, los filtros solo muestran la opción "todos".
  const [hemos, setHemos] = useState([]);
  const [tiposSangre, setTiposSangre] = useState([]);

  useEffect(() => {
    let cancelado = false;
    Promise.all([obtenerHemocomponentes(), obtenerTiposSangre()])
      .then(([h, t]) => {
        if (cancelado) return;
        setHemos(h.map((x) => x.nombre).filter(Boolean));
        setTiposSangre(t.map((x) => x.nombre).filter(Boolean));
      })
      .catch((err) => console.error("Error al cargar catálogos:", err));
    return () => { cancelado = true; };
  }, []);

  const usuarioSesion = usuario || obtenerUsuarioSesion();
  // La institución es solo la de la sesión (del JWT/login). Sin fallback a
  // localStorage ni a otra institución: un usuario sin institución no ve
  // unidades de nadie, ve el aviso de "Sin institución asignada".
  const institucionIdSesion = usuarioSesion?.institucion_id ?? null;
  const esAdminGeneral = usuarioSesion?.rol_id === 1;
  const sinInstitucion = !esAdminGeneral && !institucionIdSesion;

  const cargarUnidades = async () => {
    if (sinInstitucion) {
      setUnidades([]);
      return;
    }
    try {
      const data = await getUnidades(institucionIdSesion, ordenUnidades);
      const lista = Array.isArray(data) ? data : [];
      setUnidades(lista.map((u) => ({
        id: u.id,
        folio: u.folio || u.codigo || 'N/D',
        tipo: u.tipo || u.tipoSangre || '',
        // "Paquete globular" se muestra como "Concentrado eritrocitario":
        // es el mismo producto (ver catalogosService).
        hemocomponente: normalizarHemocomponente(u.hemocomponente || ''),
        // La columna real de la BD es fecha_extraccion: el término
        // correcto es "Fecha de extracción" (el formulario ya lo dice
        // así; la tabla decía "FECHA DE INGRESO").
        fechaExtraccion: u.fechaExtraccion || u.fechaIngreso || '',
        caducidad: u.fechaCaducidad || u.caducidad || '',
        estado: u.estado || 'Disponible',
        volumenMl: u.volumenMl || 0,
        fechaRegistro: u.fechaRegistro || '',
      })));
    } catch (err) {
      console.error("Error al cargar unidades:", err);
    }
  };

  useEffect(() => { cargarUnidades(); }, [ordenUnidades]);

  const handleGuardarUnidad = () => {
    // El modal ya registró la unidad en la API; recargamos la tabla real.
    cargarUnidades();
  };

  // Registrar la salida de la unidad seleccionada (usada o caducada).
  // Solo se puede dar salida a una unidad Disponible: el botón solo se
  // muestra en ese caso y el backend también lo valida.
  const confirmarSalida = async () => {
    if (!salidaUnidad) return;
    setSalidaCargando(true);
    try {
      await registrarSalida(salidaUnidad.id || salidaUnidad.folio, motivoSalida);
      setSalidaUnidad(null);
      setAviso({ titulo: 'Salida registrada', mensaje: 'Salida registrada con éxito.' });
      cargarUnidades();
    } catch (err) {
      setAviso({ titulo: 'Error', mensaje: String(err?.response?.data || err?.message || 'No se pudo registrar la salida.') });
    } finally {
      setSalidaCargando(false);
    }
  };

  const unidadesFiltradas = unidades.filter((u) => {
    const folioTexto = u.folio || u.codigo || '';
    const coincideFolio = folioTexto.toLowerCase().includes(busquedaFolio.toLowerCase());
    
    const coincideTipo = filtroTipo === 'todos' || u.tipo === filtroTipo;
    const coincideHemo = filtroHemo === 'todos' || u.hemocomponente === filtroHemo;
    // "Por caducar" no es un estado guardado en la BD: se calcula
    // (Disponible y caducidad en los próximos 7 días). Los demás estados
    // se comparan con el estado guardado, como antes.
    const coincideEstado = filtroEstado === 'todos'
      || (filtroEstado === 'por caducar' ? esPorCaducar(u) : (u.estado && u.estado.toLowerCase() === filtroEstado.toLowerCase()));
    
    return coincideFolio && coincideTipo && coincideHemo && coincideEstado;
  });

  return (
    <div className="dona-page-wrapper" style={{ width: '100%' }}>
      <Sidebar
        usuario={usuario}
        moduloActivo="registro"
        onCambiarModulo={onCambiarModulo}
        onLogout={onLogout}
      />
      {/* ÁREA PRINCIPAL */}
      <div className="dona-main-area" style={{ width: '100%', margin: 0 }}>
        {/* Barra superior (buscador, campana, perfil): es el mismo Navbar
            que usan los demás módulos; antes esta vista era la única sin él. */}
        <Navbar usuario={usuario} />
        <main className="dona-content-body">
          <section className="reg-page-header">
            <div className="reg-title-wrapper">
              <div className="reg-title-row">
                <h1>Registro de unidades</h1>
              </div>
              <p>Unidades de hemocomponentes ingresadas al inventario</p>
            </div>

            <button
              type="button"
              className="btn-open-modal-reg"
              onClick={() => setIsModalOpen(true)}
              disabled={sinInstitucion}
              title={sinInstitucion ? 'Tu usuario no tiene institución asignada' : undefined}
            >
              <span className="reg-action-icon">
                <img src="/assets/iconos_registroU/agregar.png" alt="" />
              </span>
              <span>Registrar unidad</span>
            </button>
          </section>

          {/* Aviso cuando el usuario no tiene institución asignada */}
          {sinInstitucion && (
            <div style={{ background: '#fef3c7', border: '1px solid #fbbf24', color: '#92400e', borderRadius: '8px', padding: '12px 16px', marginBottom: '16px', fontSize: '0.95rem' }}>
              <strong>Sin institución asignada.</strong> Pide al administrador general que te asigne una institución.
            </div>
          )}

          {/* Tarjeta de Tabla y Filtros */}
          <section className="reg-table-card">
            {/* Barra de filtros */}
            <div className="reg-filters-toolbar">
              <div className="reg-search-input-wrapper">
                <span className="reg-search-icon">
                  <img src="/assets/iconos_sidenavbar/busqueda.png" alt="" />
                </span>
                <input
                  type="text"
                  className="reg-search-input"
                  placeholder="Buscar por folio..."
                  value={busquedaFolio}
                  onChange={(e) => setBusquedaFolio(e.target.value)}
                />
              </div>

              <div className="reg-selects-group">
                <div className="reg-custom-select-wrapper">
                  <select className="reg-filter-select" value={ordenUnidades} onChange={(e) => setOrdenUnidades(e.target.value)} aria-label="Ordenar unidades">
                    <option value="recientes">Más recientes primero</option>
                    <option value="caducidad">Próximas a caducar</option>
                  </select>
                </div>
                <div className="reg-custom-select-wrapper">
                  <select className="reg-filter-select" value={filtroTipo} onChange={(e) => setFiltroTipo(e.target.value)}>
                    <option value="todos">Tipo sanguíneo</option>
                    {tiposSangre.map((t) => (
                      <option key={t} value={t}>{t}</option>
                    ))}
                  </select>
                </div>

                <div className="reg-custom-select-wrapper">
                  <select className="reg-filter-select" value={filtroHemo} onChange={(e) => setFiltroHemo(e.target.value)}>
                    <option value="todos">Hemocomponente</option>
                    {hemos.map((h) => (
                      <option key={h} value={h}>{h}</option>
                    ))}
                  </select>
                </div>

                <div className="reg-custom-select-wrapper">
                  <select className="reg-filter-select" value={filtroEstado} onChange={(e) => setFiltroEstado(e.target.value)}>
                    <option value="todos">Estado</option>
                    <option value="disponible">Disponible</option>
                    <option value="entregada">Entregada</option>
                    <option value="por caducar">Por caducar</option>
                    <option value="reservada">Reservada</option>
                    <option value="caducada">Caducada</option>
                  </select>
                </div>
              </div>
            </div>

            {/* TABLA DE REGISTRO DE UNIDADES */}
            <div className="reg-table-container">
              <table className="reg-table">
                <thead>
                  <tr>
                    <th>FOLIO</th>
                    <th>TIPO</th>
                    <th>HEMOCOMPONENTE</th>
                    <th>VOLUMEN</th>
                    <th>FECHA DE REGISTRO</th>
                    <th>FECHA DE EXTRACCIÓN</th>
                    <th>CADUCIDAD</th>
                    <th>ESTADO</th>
                    <th style={{ width: '120px' }}></th>
                  </tr>
                </thead>
                <tbody>
                  {unidadesFiltradas.length > 0 ? (
                    unidadesFiltradas.map((u, idx) => (
                      <tr key={u.folio || idx} className="reg-table-row">
                        <td className="cell-folio">{u.folio}</td>
                        <td>
                          <span className={`blood-badge blood-${u.tipo?.replace('+', 'pos').replace('-', 'neg')}`}>
                            {u.tipo}
                          </span>
                        </td>
                        <td className="cell-hemo">{u.hemocomponente}</td>
                        <td className="cell-date">{Number(u.volumenMl).toLocaleString('es-MX')} ml</td>
                        <td className="cell-date">{u.fechaRegistro ? new Intl.DateTimeFormat('es-MX', { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false, timeZone: 'America/Mexico_City' }).format(new Date(u.fechaRegistro)) : '—'}</td>
                        <td className="cell-date">{u.fechaExtraccion}</td>
                        <td className="cell-date">{u.caducidad}</td>
                        <td>
                          {/* La etiqueta es la calculada: una unidad
                              Disponible que vence en los próximos 7 días
                              se muestra como "Por caducar" (la clase CSS
                              ya existía), para que la columna coincida con
                              lo que encuentra el filtro. El estado
                              guardado sigue siendo Disponible, así que el
                              botón Salida sigue apareciendo. */}
                          <span className={`status-badge status-${(esPorCaducar(u) ? 'por caducar' : u.estado)?.toLowerCase().replace(/\s+/g, '-')}`}>
                            <span className="status-dot"></span>
                            {esPorCaducar(u) ? 'Por caducar' : u.estado}
                          </span>
                        </td>
                        <td className="cell-actions">
                          {/* Solo una unidad Disponible puede tener salida:
                              es la única acción por fila (el botón ••• sin
                              función se eliminó). */}
                          {String(u.estado || '').toLowerCase() === 'disponible' && (
                            <button
                              type="button"
                              title="Registrar salida (usada o caducada)"
                              onClick={() => { setSalidaUnidad(u); setMotivoSalida('usada'); }}
                              style={{ background: '#fef2f2', color: '#b91c1c', border: '1px solid #fecaca', padding: '4px 10px', borderRadius: '6px', cursor: 'pointer', fontWeight: 600, fontSize: '0.8rem' }}
                            >
                              Salida
                            </button>
                          )}
                        </td>
                      </tr>
                    ))
                  ) : (
                    <tr>
                      <td colSpan="9" className="reg-table-empty-cell">
                        <div className="reg-empty-placeholder">
                          <p className="reg-empty-title">Sin unidades registradas hoy (0)</p>
                          <span className="reg-empty-sub">
                            Haz clic en <strong>"+ Registrar unidad"</strong> para ingresar un registro.
                          </span>
                        </div>
                      </td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>

            {/* Pie de tabla / Paginación */}
            <div className="reg-pagination-footer">
              <span>Mostrando {unidadesFiltradas.length} de {unidades.length} unidades</span>
              <div className="reg-pagination-controls">
                <button type="button" className="reg-pagination-btn" disabled>‹</button>
                <button type="button" className="reg-pagination-btn active">1</button>
                <button type="button" className="reg-pagination-btn" disabled>›</button>
              </div>
            </div>
          </section>
        </main>
      </div>

      {/* MODAL DE REGISTRO DE UNIDAD */}
      <ModalRegistroUnidad
        isOpen={isModalOpen}
        onClose={() => setIsModalOpen(false)}
        onSaveSuccess={handleGuardarUnidad}
        usuario={usuario}
      />

      {/* MODAL DE REGISTRO DE SALIDA (usada / caducada) */}
      <ModalRegistrarSalida
        isOpen={!!salidaUnidad}
        unidad={salidaUnidad}
        motivo={motivoSalida}
        onMotivoChange={setMotivoSalida}
        onConfirmar={confirmarSalida}
        onClose={() => setSalidaUnidad(null)}
        cargando={salidaCargando}
      />

      {/* Aviso sencillo (modal) en lugar de alert() */}
      <ModalAviso
        isOpen={!!aviso}
        titulo={aviso?.titulo || 'Aviso'}
        mensaje={aviso?.mensaje}
        onClose={() => setAviso(null)}
      />
    </div>
  );
}
