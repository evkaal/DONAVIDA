import React, { useState, useEffect } from 'react';
import { obtenerUsuarioSesion } from '../../services/sesionService';
import './StockInventario.css';
import { Sidebar, Navbar } from '../../components/layout';
import ModalConfigurarAlertas from './ModalConfigurarAlertas';
import { obtenerStockInstitucion } from '../../services/stockService';
import { obtenerInstituciones } from '../../services/usuariosService';
import { normalizarHemocomponente } from '../../services/catalogosService';

export default function StockInventario({ usuario, onCambiarModulo, onLogout }) {
  // Estado del modal de configuración de alertas y mínimos
  const [isModalAlertasOpen, setIsModalAlertasOpen] = useState(false);
  // Institución seleccionada en el filtro (id como string; '' = la propia)
  const [hospitalSeleccionado, setHospitalSeleccionado] = useState('');
  const [institucionesList, setInstitucionesList] = useState([]);

  const usuarioSesion = usuario || obtenerUsuarioSesion();
  const esAdminGeneral = usuarioSesion?.rol_id === 1;
  // La institución es solo la de la sesión. Sin fallback: un usuario sin
  // institución no ve el stock de nadie, ve el aviso.
  const institucionPropiaId = usuarioSesion?.institucion_id ?? null;
  const sinInstitucion = !esAdminGeneral && !institucionPropiaId;

  const cargarStock = async (institucionId) => {
    const data = await obtenerStockInstitucion(institucionId);
    if (!data) return;
    if (data.kpis) setKpis((prev) => ({ ...prev, ...data.kpis }));
    if (Array.isArray(data.matriz)) setMatrizStock(data.matriz);
    if (data.totalesColumnas) setTotalesColumnas(data.totalesColumnas);
    if (Array.isArray(data.alertas)) setAlertasStock(data.alertas);
    // "Paquete globular" se muestra como "Concentrado eritrocitario":
    // es el mismo producto (ver catalogosService).
    if (Array.isArray(data.proximasCaducar)) setUnidadesCaducidad(data.proximasCaducar.map((u) => ({ ...u, hemocomponente: normalizarHemocomponente(u.hemocomponente) })));
  };

  useEffect(() => {
    const init = async () => {
      const lista = await obtenerInstituciones();
      setInstitucionesList(lista);
      if (sinInstitucion) return;
      // Admin general ve todas; los demás solo su institución.
      const idInicial = esAdminGeneral ? '' : institucionPropiaId;
      setHospitalSeleccionado(idInicial || '');
      await cargarStock(esAdminGeneral ? 0 : institucionPropiaId);
    };
    init();
  }, []);

  const handleCambiarHospital = (e) => {
    const id = e.target.value;
    setHospitalSeleccionado(id);
    cargarStock(id === '' ? 0 : id);
  };

  const hospitalNombreSeleccionado = hospitalSeleccionado === ''
    ? 'Todas las instituciones'
    : (institucionesList.find(
        (inst) => String(inst.id) === String(hospitalSeleccionado)
      )?.nombre || usuarioSesion?.institucion || 'Sin institución');

  // KPIs Superiores (Conectar con endpoint)
  const [kpis, setKpis] = useState({
    unidadesDisponibles: 0,
    tiposConExistencia: 0,
    bajoMinimo: 0,
    totalCombinaciones: 0,
    sinExistencias: 0,
    detalleSinExistencias: 'Sin incidencias',
    porCaducar: 0,
    diasCaducidad: 7
  });

  // Matriz de existencias (Conectar con back)
  const [matrizStock, setMatrizStock] = useState([]);

  // Totales de las columnas de la matriz (0 en blanco)
  const [totalesColumnas, setTotalesColumnas] = useState({
    sangreTotal: 0,
    concEritrocitario: 0,
    plasmaFresco: 0,
    plaquetas: 0,
    granTotal: 0
  });

  // Alertas de Stock (Conectar con GET /api/stock/alertas)
  const [alertasStock, setAlertasStock] = useState([]);

  // Unidades Próximas a Caducar (GET /api/stock/proximas-caducar)
  const [unidadesCaducidad, setUnidadesCaducidad] = useState([]);

  // Renderizador de cada celda de la matriz según su estado
  const renderCeldaStock = (celda) => {
    if (!celda) return null;

    if (celda.estado === 'sin_existencia') {
      return (
        <div className="stock-cell-box cell-sin-existencia">
          <span className="stock-cell-cant">0</span>
          <span className="stock-cell-sub">{(celda.volumenMl || 0).toLocaleString('es-MX')} ml</span>
          <span className="stock-cell-tag-danger">Sin existencias</span>
        </div>
      );
    }
    if (celda.estado === 'bajo') {
      return (
        <div className="stock-cell-box cell-bajo-minimo">
          <span className="stock-cell-cant">{celda.cant}</span>
          <span className="stock-cell-sub">{(celda.volumenMl || 0).toLocaleString('es-MX')} ml</span>
          <span className="stock-cell-sub">mín. {celda.min} u · {(celda.stockMinimoMl || 0).toLocaleString('es-MX')} ml</span>
        </div>
      );
    }
    return (
      <div className="stock-cell-box cell-normal">
        <span className="stock-cell-cant">{celda.cant}</span>
        <span className="stock-cell-sub">{(celda.volumenMl || 0).toLocaleString('es-MX')} ml</span>
        <span className="stock-cell-sub">mín. {celda.min} u · {(celda.stockMinimoMl || 0).toLocaleString('es-MX')} ml</span>
      </div>
    );
  };

  return (
    <div className="dona-page-wrapper">
      <Sidebar
        usuario={usuario}
        moduloActivo="stock"
        onCambiarModulo={onCambiarModulo}
        onLogout={onLogout}
      />

      <div className="dona-main-area">
        <Navbar
          usuario={usuario}
          placeholder="Buscar unidad, folio o solicitud..."
        />

        {/* CONTENIDO DEL MÓDULO */}
        <main className="dona-content-body stock-content-body">
          <section className="stock-page-header">
            <div className="stock-title-group">
              <h1>Stock de inventario</h1>
              <p>{esAdminGeneral
                ? "Existencias de toda la red, por tipo de sangre y hemocomponente"
                : "Existencias por tipo de sangre y hemocomponente frente al mínimo configurado"}</p>
            </div>

            <div className="stock-header-actions">
              <div className="stock-hospital-selector-wrapper">
                <span className="stock-hospital-icon">
                  <img src="/assets/iconos_registroU/edificio.png" alt="Icono de hospital" />
                </span>
                <select
                  className="stock-hospital-select"
                  value={hospitalSeleccionado}
                  onChange={handleCambiarHospital}
                >
                  {esAdminGeneral && <option value="">Todas las instituciones</option>}
                  {esAdminGeneral
                    ? institucionesList.map((inst) => (
                        <option key={inst.id} value={inst.id}>{inst.nombre}</option>
                      ))
                    : institucionesList
                        .filter((inst) => String(inst.id) === String(institucionPropiaId))
                        .map((inst) => (
                          <option key={inst.id} value={inst.id}>{inst.nombre}</option>
                        ))}
                </select>
              </div>

              <button
                type="button"
                className="stock-btn-config"
                onClick={() => setIsModalAlertasOpen(true)}
              >
                <span className="stock-action-icon">
                  <img src="/assets/iconos_stockU/ajustes.png" alt="Icono de configuración" />
                </span>
                <span>Configurar mínimos</span>
              </button>
            </div>
          </section>

          {/* Aviso cuando el usuario no tiene institución asignada: sin
              institución no se muestra el stock de nadie. */}
          {sinInstitucion && (
            <div style={{ background: '#fef3c7', border: '1px solid #fbbf24', color: '#92400e', borderRadius: '8px', padding: '12px 16px', marginBottom: '16px', fontSize: '0.95rem' }}>
              <strong>Sin institución asignada.</strong> Pide al administrador general que te asigne una institución.
            </div>
          )}

          {/* Conectar con endpoint para el resumen*/}
          {!sinInstitucion && (
          <>
          <section className="stock-kpi-grid">
            {/* KPI 1: Unidades Disponibles */}
            <div className="stock-kpi-card">
              <div className="stock-kpi-header">
                <span className="stock-kpi-label">Unidades disponibles</span>
                <span className="stock-kpi-badge badge-blood">
                  <img src="/assets/iconos_dash/sangre.png" alt="Sangre" className="stock-kpi-icon-img" />
                </span>
              </div>
              <div className="stock-kpi-value">{(kpis.volumenDisponibleMl || 0).toLocaleString('es-MX')} ml</div>
              <span className="stock-kpi-subtext">{kpis.unidadesDisponibles} unidades · {kpis.tiposConExistencia} tipos de sangre</span>
            </div>

            {/* KPI 2: Bajo el mínimo */}
            <div className="stock-kpi-card">
              <div className="stock-kpi-header">
                <span className="stock-kpi-label">Bajo el mínimo</span>
                <span className="stock-kpi-badge badge-warning">
                  <img src="/assets/iconos_dash/advertencia.png" alt="Alerta" className="stock-kpi-icon-img" />
                </span>
              </div>
              <div className="stock-kpi-value">{kpis.bajoMinimo}</div>
              <span className="stock-kpi-subtext text-warning-strong">
                Combinaciones bajo el mínimo
              </span>
            </div>

            {/* KPI 3: Sin existencias */}
            <div className="stock-kpi-card">
              <div className="stock-kpi-header">
                <span className="stock-kpi-label">Sin existencias</span>
                <span className="stock-kpi-badge badge-danger">
                  <img src="/assets/iconos_stockU/prohibido.png" alt="Prohibido" className="stock-kpi-icon-img" />
                </span>
              </div>
              <div className="stock-kpi-value">{kpis.sinExistencias}</div>
              <span className="stock-kpi-subtext text-danger-strong">Combinaciones sin unidades</span>
            </div>

            {/* KPI 4: Por caducar */}
            <div className="stock-kpi-card">
              <div className="stock-kpi-header">
                <span className="stock-kpi-label">Por caducar</span>
                <span className="stock-kpi-badge badge-clock">
                  <img src="/assets/iconos_dash/reloj.png" alt="Reloj" className="stock-kpi-icon-img" />
                </span>
              </div>
              <div className="stock-kpi-value">{kpis.porCaducar}</div>
              <span className="stock-kpi-subtext text-amber-strong">
                En los próximos {kpis.diasCaducidad} días
              </span>
            </div>
          </section>

          {/* SECCIÓN INTERMEDIA: MATRIZ DE STOCK + ALERTAS*/}
          <section className="stock-middle-grid">
            {/* TARJETA IZQUIERDA: MATRIZ POR TIPO Y HEMOCOMPONENTE */}
            <div className="stock-card stock-matrix-card">
              <div className="stock-card-header">
                <div className="stock-card-title-group">
                  <h2 className="stock-card-title">Existencias por tipo de sangre</h2>
                  <p className="stock-card-subtitle">Volumen, unidades disponibles y mínimo configurado por celda</p>
                </div>

                {/* Leyenda de colores */}
                <div className="stock-matrix-legend">
                  <div className="legend-item">
                    <span className="legend-indicator indicator-normal"></span>
                    <span>Normal</span>
                  </div>
                  <div className="legend-item">
                    <span className="legend-indicator indicator-bajo"></span>
                    <span>Bajo mínimo</span>
                  </div>
                  <div className="legend-item">
                    <span className="legend-indicator indicator-sin-existencia"></span>
                    <span>Sin existencias</span>
                  </div>
                </div>
              </div>

              {/* TABLA MATRIZ */}
              <div className="stock-matrix-table-container">
                <table className="stock-matrix-table">
                  <thead>
                    <tr>
                      <th className="th-tipo">TIPO</th>
                      <th>
                        <div className="th-hemo-header">
                          <span className="th-hemo-name">Sangre total</span>
                          <span className="th-hemo-sub">450 ml · 35 d</span>
                        </div>
                      </th>
                      <th>
                        <div className="th-hemo-header">
                          <span className="th-hemo-name">Concentrado eritrocitario</span>
                          <span className="th-hemo-sub">300 ml · 42 d</span>
                        </div>
                      </th>
                      <th>
                        <div className="th-hemo-header">
                          <span className="th-hemo-name">Plasma fresco</span>
                          <span className="th-hemo-sub">250 ml · 365 d</span>
                        </div>
                      </th>
                      <th>
                        <div className="th-hemo-header">
                          <span className="th-hemo-name">Plaquetas</span>
                          <span className="th-hemo-sub">250 ml · 5 d</span>
                        </div>
                      </th>
                      <th className="th-total">TOTAL</th>
                    </tr>
                  </thead>
                  <tbody>
                    {matrizStock.length > 0 ? (
                      matrizStock.map((row) => (
                        <tr key={row.tipo} className="stock-matrix-row">
                          <td className="cell-tipo-sangre">
                            <span className={`blood-badge blood-${row.tipo.replace('+', 'pos').replace('-', 'neg')}`}>
                              {row.tipo}
                            </span>
                          </td>
                          <td className="cell-stock-val">{renderCeldaStock(row.sangreTotal)}</td>
                          <td className="cell-stock-val">{renderCeldaStock(row.concEritrocitario)}</td>
                          <td className="cell-stock-val">{renderCeldaStock(row.plasmaFresco)}</td>
                          <td className="cell-stock-val">{renderCeldaStock(row.plaquetas)}</td>
                          <td className="cell-row-total">{row.total}<br /><small>{(row.volumenMl || 0).toLocaleString('es-MX')} ml</small></td>
                        </tr>
                      ))
                    ) : (
                      <tr>
                        <td colSpan="6" className="stock-empty-cell">
                          <div className="stock-empty-placeholder">
                            <p className="stock-empty-title">Sin existencias registradas en el inventario (0)</p>
                            <span className="stock-empty-sub">
                              Aún no hay existencias registradas en el inventario.
                            </span>
                          </div>
                        </td>
                      </tr>
                    )}
                  </tbody>
                  {matrizStock.length > 0 && (
                    <tfoot>
                      <tr className="stock-matrix-tfoot-row">
                        <td className="tfoot-label">Total</td>
                        <td className="tfoot-col-total">{totalesColumnas.sangreTotal}<br /><small>{(totalesColumnas.sangreTotalMl || 0).toLocaleString('es-MX')} ml</small></td>
                        <td className="tfoot-col-total">{totalesColumnas.concEritrocitario}<br /><small>{(totalesColumnas.concEritrocitarioMl || 0).toLocaleString('es-MX')} ml</small></td>
                        <td className="tfoot-col-total">{totalesColumnas.plasmaFresco}<br /><small>{(totalesColumnas.plasmaFrescoMl || 0).toLocaleString('es-MX')} ml</small></td>
                        <td className="tfoot-col-total">{totalesColumnas.plaquetas}<br /><small>{(totalesColumnas.plaquetasMl || 0).toLocaleString('es-MX')} ml</small></td>
                        <td className="tfoot-gran-total">{totalesColumnas.granTotal}<br /><small>{(totalesColumnas.granTotalMl || 0).toLocaleString('es-MX')} ml</small></td>
                      </tr>
                    </tfoot>
                  )}
                </table>
              </div>
            </div>

            {/* TARJETA DERECHA: ALERTAS DE STOCK */}
            <div className="stock-card stock-alerts-card">
              <div className="stock-card-header">
                <div className="stock-card-title-group">
                  <div className="stock-alerts-title-row">
                    <h2 className="stock-card-title">Alertas de stock</h2>
                    <span className="stock-alerts-counter-badge">{alertasStock.length}</span>
                  </div>
                  <p className="stock-card-subtitle">Requieren atención</p>
                </div>
              </div>

              {/* LISTA DE ALERTAS */}
              {alertasStock.length > 0 ? (
                <div className="stock-alerts-list">
                  {alertasStock.map((alerta) => (
                    <div key={alerta.id} className="stock-alert-item">
                      <div className="stock-alert-icon-col">
                        {alerta.tipoAlerta === 'critica' && (
                          <div className="stock-alert-icon-badge alert-critica">
                            <img src="/assets/iconos_stockU/prohibido.png" alt="Prohibido" className="stock-kpi-icon-img" />
                          </div>
                        )}
                        {alerta.tipoAlerta === 'advertencia' && (
                          <div className="stock-alert-icon-badge alert-advertencia">
                            <img src="/assets/iconos_dash/advertencia.png" alt="Advertencia" className="stock-kpi-icon-img" />
                          </div>
                        )}
                        {alerta.tipoAlerta === 'caducidad' && (
                          <div className="stock-alert-icon-badge alert-caducidad">
                            <img src="/assets/iconos_dash/reloj.png" alt="Reloj" className="stock-kpi-icon-img" />
                          </div>
                        )}
                      </div>

                      <div className="stock-alert-info">
                        <span className="stock-alert-title">{alerta.titulo}</span>
                        <span className="stock-alert-desc">{alerta.descripcion}</span>
                      </div>

                      <div className="stock-alert-time">{alerta.tiempo}</div>
                    </div>
                  ))}
                </div>
              ) : (
                <div className="stock-alerts-empty">
                  <p className="stock-empty-title">Sin alertas de stock pendientes (0)</p>
                  <span className="stock-empty-sub">
                    No hay niveles por debajo del mínimo ni unidades por caducar.
                  </span>
                </div>
              )}

              {/* Botón ver todas las alertas */}
              <button
                type="button"
                className="stock-btn-see-all-alerts"
                onClick={() => {
                  /* Navegación a histórico */
                  onCambiarModulo && onCambiarModulo('historico');
                }}
              >
                Ver todas las alertas
              </button>
            </div>
          </section>

          {/* SECCIÓN INFERIOR: PRÓXIMAS A CADUCAR
              Conectar con GET (endpoint)*/}
          <section className="stock-card stock-expiring-card">
            <div className="stock-card-header">
              <div className="stock-card-title-group">
                <h2 className="stock-card-title">Próximas a caducar</h2>
                <p className="stock-card-subtitle">
                  Unidades con caducidad en los próximos 7 días · {unidadesCaducidad.length} en total
                </p>
              </div>

              <button
                type="button"
                className="stock-link-see-all"
                onClick={() => onCambiarModulo && onCambiarModulo('historico')}
              >
                Ver todas
              </button>
            </div>

            {/* TABLA DE UNIDADES POR CADUCAR */}
            <div className="stock-expiring-table-container">
              <table className="stock-expiring-table">
                <thead>
                  <tr>
                    <th>CÓDIGO DE UNIDAD</th>
                    <th>TIPO</th>
                    <th>HEMOCOMPONENTE</th>
                    <th>FECHA DE EXTRACCIÓN</th>
                    <th>FECHA DE CADUCIDAD</th>
                    <th>VIGENCIA RESTANTE</th>
                  </tr>
                </thead>
                <tbody>
                  {unidadesCaducidad.length > 0 ? (
                    unidadesCaducidad.map((u) => (
                      <tr key={u.codigo} className="stock-expiring-row">
                        <td className="cell-unit-code">{u.codigo}</td>
                        <td>
                          <span className={`blood-badge blood-${u.tipo.replace('+', 'pos').replace('-', 'neg')}`}>
                            {u.tipo}
                          </span>
                        </td>
                        <td className="cell-unit-hemo">{u.hemocomponente}</td>
                        <td className="cell-unit-date">{u.fechaExtraccion}</td>
                        <td className="cell-unit-date">{u.fechaCaducidad}</td>
                        <td>
                          <span className="stock-vigencia-badge">
                            <span className="vigencia-dot"></span>
                            {u.vigenciaRestante}
                          </span>
                        </td>
                      </tr>
                    ))
                  ) : (
                    <tr>
                      <td colSpan="6" className="stock-empty-cell">
                        <div className="stock-empty-placeholder">
                          <p className="stock-empty-title">Sin unidades próximas a caducar (0)</p>
                          <span className="stock-empty-sub">
                            No hay unidades con caducidad cercana.
                          </span>
                        </div>
                      </td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>
          </section>
          </>
          )}
        </main>
      </div>

      {/* MODAL CONFIGURAR ALERTAS / MÍNIMOS */}
      <ModalConfigurarAlertas
        isOpen={isModalAlertasOpen}
        onClose={() => setIsModalAlertasOpen(false)}
        hospital={hospitalNombreSeleccionado}
        usuario={usuario}
        onGuardar={(config) => {
          console.log('[STOCK] Nueva configuración de alertas guardada:', config);
        }}
      />
    </div>
  );
}
