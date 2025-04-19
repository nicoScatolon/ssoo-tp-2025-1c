package main

import (

	// "net/http"
	// "strconv"

	"github.com/sisoputnfrba/tp-golang/kernel/utils"
)

func main() {
	utils.ConfigurarLogger()
	//utils.InicializarConfiguracion()
	utils.IniciarServidor()
	// go func() {
	utils.EnviarMensajeMemoria()
	// }()

	//select {}
}
