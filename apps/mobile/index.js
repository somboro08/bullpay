import {AppRegistry} from 'react-native';
import App from './src/App';
import SheetApp from './src/SheetApp';
import {name as appName} from './app.json';

AppRegistry.registerComponent(appName, () => App);
AppRegistry.registerComponent('BullpaySheet', () => SheetApp);
