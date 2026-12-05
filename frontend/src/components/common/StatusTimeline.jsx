import React from 'react';
import './StatusTimeline.css';

const steps = ['Pendiente', 'Aceptada', 'Envío', 'Recibida'];

export default function StatusTimeline({ status, compact = false }) {
  const normalizedStatus = String(status || '').toLowerCase();
  if (normalizedStatus === 'rechazada' || normalizedStatus === 'cancelada') {
    const label = normalizedStatus === 'rechazada' ? 'Rechazada' : 'Cancelada';
    return (
      <div className={`solicitud-flow solicitud-flow-terminal${compact ? ' solicitud-flow-compact' : ''}`} role="status">
        <strong>{label}</strong>
        <span>La transferencia no se completó.</span>
      </div>
    );
  }

  const isEnEnvio = normalizedStatus === 'en_envio' || normalizedStatus === 'aceptada';
  const isReceived = normalizedStatus === 'recibida' || normalizedStatus === 'completada';
  const activeIndex = isReceived ? 3 : isEnEnvio ? 2 : 0;
  const completedIndex = isReceived ? 3 : isEnEnvio ? 1 : -1;
  const progress = isReceived ? 100 : (activeIndex / (steps.length - 1)) * 100;
  const currentLabel = isReceived ? 'Recibida' : isEnEnvio ? 'En envío' : 'Pendiente';
  const caption = isReceived
    ? 'Recepción confirmada. La unidad ya forma parte del inventario del hospital.'
    : isEnEnvio
      ? 'El banco aceptó y reservó la unidad; el hospital confirma la recepción física.'
      : 'La solicitud espera respuesta del banco receptor.';

  return (
    <section
      className={`solicitud-flow${compact ? ' solicitud-flow-compact' : ''}`}
      role="group"
      aria-label={`Estado de la solicitud: ${currentLabel}`}
    >
      <div className="solicitud-flow-heading">
        <strong>Seguimiento del traslado</strong>
        <span className="solicitud-flow-current">{currentLabel}</span>
      </div>
      <div className="solicitud-flow-track" style={{ '--flow-progress': `${progress}%` }}>
        <span className="solicitud-flow-rail" aria-hidden="true" />
        <span className="solicitud-flow-progress" aria-hidden="true" />
        <ol className="solicitud-flow-steps">
          {steps.map((step, index) => {
            const complete = index <= completedIndex;
            const current = index === activeIndex && !isReceived;
            return (
              <li
                key={step}
                className={`solicitud-flow-step${complete ? ' is-complete' : ''}${current ? ' is-current' : ''}`}
                aria-current={current ? 'step' : undefined}
              >
                <span className="solicitud-flow-node" aria-hidden="true">{complete ? '✓' : index + 1}</span>
                <span className="solicitud-flow-label">{step}</span>
              </li>
            );
          })}
        </ol>
      </div>
      {!compact && <p className="solicitud-flow-caption">{caption}</p>}
    </section>
  );
}
