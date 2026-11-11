package storage

// Migration 13 keeps the original provider operation and adds a session-owned
// manual review row. That proven mapping fences the owning session, rather than
// every future Controller. Retirement is local acknowledgement, not a provider
// outcome. Pending calls and modern attempts retain their existing guards.
const mappedLegacySubmitOperationsSQL = `SELECT p.operation_id
FROM provider_operation_attempts p
JOIN mutation_attempt_details m USING(operation_id)
JOIN primary_session_bindings b ON b.subject_id=p.subject_id AND b.run_id=m.target_ref
JOIN submit_attempts s ON s.subject_id=p.subject_id AND s.session_id=b.session_id AND s.attempt_id=p.operation_id
WHERE p.operation_kind='SubmitTurn' AND p.state='outcome_unknown'
  AND s.state IN ('manual','retired')
  AND NOT EXISTS (SELECT 1 FROM submit_attempt_details d
    WHERE d.subject_id=s.subject_id AND d.session_id=s.session_id AND d.attempt_id=s.attempt_id)`
