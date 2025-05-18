package main

import (
	"net/http"
	"github.com/sisoputnfrba/tp-golang/memoria/utils"

)

func main() {
	utils.ConfigurarLogger()
	utils.IniciarServidor()

	http.HandleFunc("POST /handshake", utils.LeerInstruccionesProceso) 



}
