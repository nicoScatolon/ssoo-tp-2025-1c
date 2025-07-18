package main

import (
	"net/http"

	"github.com/sisoputnfrba/tp-golang/memoria/utils"
)

func main() {
	utils.ConfigurarLogger()
	utils.IniciarServidor()

	http.HandleFunc("/pedir-instruccion", utils.RecibirSolicitudDeIntruccionDeCPU)


	http.HandleFunc("POST /inicializar-proceso-en-memoria", utils.InicializarProceso)
	http.HandleFunc("/obtener-marco", utils.DevolverMarcoPorIndice)
	http.HandleFunc("/suspender-proceso", utils.SuspenderProceso) //revisar func
	http.HandleFunc("/des-suspender-proceso", utils.DesSuspenderProceso) //revisar func
	http.HandleFunc("/realizar-dump", utils.MemoryDump) //revisar func
	http.HandleFunc("/finalizar-proceso", utils.FinalizarProceso)
}
