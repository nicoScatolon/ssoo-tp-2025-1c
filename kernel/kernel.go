package main

import (

	// "net/http"
	// "strconv"

	"github.com/sisoputnfrba/tp-golang/kernel/utils"
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

func main() {
	connectionUtils.ConfigurarLogger("logsKernel.log")

	utils.IniciarServidor()

	utils.EnviarMensajeMemoria()
}
