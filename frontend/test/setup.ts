import * as config from "./config";

export const setup = () => {
  console.log("Starting Client Tests");
  console.log({
    PORT: config.PORT,
    HOST: config.HOST,
    BASE_URL: config.BASE_URL,
  });
};
