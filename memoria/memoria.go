package main

import (
	"net/http"

	"github.com/sisoputnfrba/tp-golang/memoria/utils"
)

func main() {
	utils.ConfigurarLogger()
	utils.IniciarServidor()

	http.HandleFunc("POST /handshake", utils.LeerInstruccionesProceso)
	http.HandleFunc("/pedir-instruccion", utils.RecibirSolicitudDeIntruccionDeCPU)
	http.HandleFunc("/espacio-libre", utils.ObtenerEspacioLibre)
	http.HandleFunc("POST /inicializar-proceso-en-memoria", utils.InicializarProceso)
	

}
