package observability

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	siemDeliveredTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "datasafe_siem_delivered_total",
		Help: "SIEM frames that were written to the collector.",
	})
	siemFailedTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "datasafe_siem_failed_total",
		Help: "SIEM delivery attempts that failed.",
	})
	siemRetriesTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "datasafe_siem_retries_total",
		Help: "SIEM delivery attempts made after a previous failure.",
	})
)

func AddSIEMDelivered() { siemDeliveredTotal.Inc() }
func AddSIEMFailed()    { siemFailedTotal.Inc() }
func AddSIEMRetry()     { siemRetriesTotal.Inc() }
